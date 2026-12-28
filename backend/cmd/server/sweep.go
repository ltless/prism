package main

import (
	"context"
	"database/sql"
	"log"
	"time"

	"github.com/ltless/prism/internal/db"
	mw "github.com/ltless/prism/internal/media"
)

// maintenanceInterval is how often the Janitor walks storage to reclaim orphan
// files. Interrupted post-processing is recovered more often so uploads do not
// stay stuck in "processing" for hours after a crash.
const (
	maintenanceInterval       = 6 * time.Hour
	processingRequeueInterval = 5 * time.Minute
	trashRetentionInterval    = 6 * time.Hour
)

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
		runRequeue := func() {
			if requeue == nil {
				return
			}
			runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			if n, err := requeue(runCtx); err != nil {
				if ctx.Err() == nil {
					log.Printf("processing requeue: %v", err)
				}
			} else if n > 0 {
				log.Printf("processing requeue scheduled %d items", n)
			}
		}
		runSweep := func() {
			runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			n, err := sweepOrphans(runCtx, sqlDB, pool, storage)
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("orphan sweep: %v", err)
				}
				return
			}
			if n > 0 {
				log.Printf("orphan sweep removed %d files", n)
			}
		}

		runTrashRetention := func() {
			if trashRetention == nil {
				return
			}
			runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			if n, err := trashRetention(runCtx); err != nil {
				if ctx.Err() == nil {
					log.Printf("trash retention: %v", err)
				}
			} else if n > 0 {
				log.Printf("trash retention removed %d items", n)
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
		log.Printf("orphan sweep skipped: no users")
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
