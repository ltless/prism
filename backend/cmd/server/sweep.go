package main

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/ltless/prism/internal/db"
	mw "github.com/ltless/prism/internal/media"
	"github.com/ltless/prism/internal/metrics"
)

// maintenanceInterval is how often the Janitor walks storage to reclaim orphan
// files. Interrupted post-processing is recovered more often so uploads do not
// stay stuck in "processing" for hours after a crash.
const (
	maintenanceInterval       = 6 * time.Hour
	processingRequeueInterval = 5 * time.Minute
	trashRetentionInterval    = 6 * time.Hour
)

// requeueFailureAlertThreshold is the number of consecutive failed requeue
// passes after which the maintenance loop escalates to an alert-level log and
// increments the alert counter. A single transient tenant-connect failure
// stays a warning; a streak means recovery is broken.
const requeueFailureAlertThreshold = 3

// observeRequeueOutcome updates requeue metrics and emits structured logs. It
// returns the new consecutive-failure count and whether an alert was raised.
func observeRequeueOutcome(consecutiveFailures *int, n int, err error) (int, bool) {
	if err != nil {
		*consecutiveFailures++
		failures := *consecutiveFailures
		metrics.Default.Inc("prism_processing_requeue_failures_total")
		metrics.Default.SetGauge("prism_processing_requeue_consecutive_failures", int64(failures))
		if failures >= requeueFailureAlertThreshold {
			metrics.Default.Inc("prism_processing_requeue_alerts_total")
			slog.Error("processing requeue alert",
				"event", "processing_requeue_alert",
				"consecutive_failures", failures,
				"threshold", requeueFailureAlertThreshold,
				"error", err.Error(),
			)
			return failures, true
		}
		slog.Warn("processing requeue failed",
			"event", "processing_requeue_failed",
			"consecutive_failures", failures,
			"error", err.Error(),
		)
		return failures, false
	}

	if *consecutiveFailures > 0 {
		slog.Info("processing requeue recovered",
			"event", "processing_requeue_recovered",
			"after_failures", *consecutiveFailures,
		)
	}
	*consecutiveFailures = 0
	metrics.Default.SetGauge("prism_processing_requeue_consecutive_failures", 0)
	metrics.Default.Inc("prism_processing_requeue_runs_total")
	if n > 0 {
		metrics.Default.Add("prism_processing_requeue_items_total", int64(n))
		slog.Info("processing requeue scheduled",
			"event", "processing_requeue_scheduled",
			"items", n,
		)
	}
	return 0, false
}

// startOrphanSweep reclaims media files whose rows are already gone,
// requeues interrupted media post-processing, and purges trash older than the
// retention window. Runs after listen so a slow walk cannot delay startup,
// then repeats until ctx is cancelled. Zero users skips the walk: an empty
// database pointed at a real library must not wipe it.
func startOrphanSweep(
	ctx context.Context,
	sqlDB *sql.DB,
	pool *db.TenantPool,
	storage *mw.Storage,
	requeue func(context.Context) (int, error),
	trashRetention func(context.Context) (int, error),
) {
	go func() {
		consecutiveRequeueFailures := 0
		runRequeue := func() {
			if requeue == nil {
				return
			}
			runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			n, err := requeue(runCtx)
			if err != nil && ctx.Err() != nil {
				return
			}
			consecutiveRequeueFailures, _ = observeRequeueOutcome(&consecutiveRequeueFailures, n, err)
		}
		runSweep := func() {
			runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			n, err := sweepOrphans(runCtx, sqlDB, pool, storage)
			if err != nil {
				if ctx.Err() == nil {
					metrics.Default.Inc("prism_orphan_sweep_failures_total")
					slog.Warn("orphan sweep failed",
						"event", "orphan_sweep_failed",
						"error", err.Error(),
					)
				}
				return
			}
			if n > 0 {
				metrics.Default.Add("prism_orphan_sweep_removed_files_total", int64(n))
				slog.Info("orphan sweep removed files",
					"event", "orphan_sweep_removed",
					"files", n,
				)
			}
		}

		runTrashRetention := func() {
			if trashRetention == nil {
				return
			}
			runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			n, err := trashRetention(runCtx)
			if err != nil {
				if ctx.Err() == nil {
					metrics.Default.Inc("prism_trash_retention_failures_total")
					slog.Warn("trash retention failed",
						"event", "trash_retention_failed",
						"error", err.Error(),
					)
				}
			} else if n > 0 {
				metrics.Default.Add("prism_trash_retention_removed_items_total", int64(n))
				slog.Info("trash retention removed items",
					"event", "trash_retention_removed",
					"items", n,
				)
			}
		}

		runRequeue()
		runSweep()
		runTrashRetention()
		requeueTicker := time.NewTicker(processingRequeueInterval)
		defer requeueTicker.Stop()
		sweepTicker := time.NewTicker(maintenanceInterval)
		defer sweepTicker.Stop()
		trashTicker := time.NewTicker(trashRetentionInterval)
		defer trashTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-requeueTicker.C:
				runRequeue()
			case <-sweepTicker.C:
				runSweep()
			case <-trashTicker.C:
				runTrashRetention()
			}
		}
	}()
}

func sweepOrphans(ctx context.Context, sqlDB *sql.DB, pool *db.TenantPool, storage *mw.Storage) (int, error) {
	rows, err := sqlDB.QueryContext(ctx, `SELECT id, image, cover_image FROM users`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	keep := mw.OrphanKeep{
		Hashes:   map[string]map[string]struct{}{},
		Profiles: map[string]map[string]struct{}{},
	}
	var userIDs []string
	for rows.Next() {
		var id string
		var image, cover sql.NullString
		if err := rows.Scan(&id, &image, &cover); err != nil {
			return 0, err
		}
		userIDs = append(userIDs, id)
		profiles := map[string]struct{}{}
		if image.Valid && image.String != "" {
			profiles[image.String] = struct{}{}
		}
		if cover.Valid && cover.String != "" {
			profiles[cover.String] = struct{}{}
		}
		keep.Profiles[id] = profiles
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(userIDs) == 0 {
		slog.Info("orphan sweep skipped: no users", "event", "orphan_sweep_skipped")
		return 0, nil
	}

	for _, id := range userIDs {
		hashes, err := userHashes(ctx, pool, id)
		if err != nil {
			return 0, err
		}
		keep.Hashes[id] = hashes
	}
	return storage.SweepOrphans(keep)
}

func userHashes(ctx context.Context, pool *db.TenantPool, userID string) (map[string]struct{}, error) {
	tdb, err := pool.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	defer tdb.Close()

	rows, err := tdb.Query(ctx, `SELECT hash FROM media`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hashes := map[string]struct{}{}
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return nil, err
		}
		hashes[hash] = struct{}{}
	}
	return hashes, rows.Err()
}
