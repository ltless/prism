package media

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"strings"
	"time"

	"github.com/ltless/prism/internal/metrics"
)

// processingStaleAfter is how old a pending/processing media row must be
// before the maintenance loop treats it as abandoned by a crashed/interrupted
// worker and requeues it.
const processingStaleAfter = 10 * time.Minute

// Processing backlog thresholds for structured alerts. Pending jobs above the
// first threshold or permanently failed jobs above the second indicate a
// stalled worker or a systemic processing failure.
const (
	processingPendingAlertThreshold = 100
	processingFailedAlertThreshold  = 25
)

// trashRetention is how long trashed media is kept before the maintenance loop
// purges it permanently. Matches the 30-day promise shown in the trash UI.
const trashRetention = 30 * 24 * time.Hour

// RunTrashRetention permanently deletes trashed media older than
// trashRetention for every user. File removal runs off the maintenance path
// through deleteFilesAsync. Returns the number of rows purged.
func (h *Handler) RunTrashRetention(ctx context.Context) (int, error) {
	if h.svc == nil || h.svc.globalDB == nil {
		return 0, fmt.Errorf("global db not configured")
	}
	rows, err := h.svc.globalDB.QueryContext(ctx, `SELECT id FROM users ORDER BY id`)
	if err != nil {
		return 0, fmt.Errorf("list users: %w", err)
	}
	var userIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan user: %w", err)
		}
		userIDs = append(userIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("iterate users: %w", err)
	}
	rows.Close()

	cutoff := time.Now().Add(-trashRetention).UnixMilli()
	purged := 0
	for _, userID := range userIDs {
		if ctx.Err() != nil {
			return purged, ctx.Err()
		}
		items, err := h.svc.AutoCleanup(ctx, userID, &cutoff)
		if err != nil {
			log.Printf("trash retention %s: %v", userID, err)
			continue
		}
		if len(items) == 0 {
			continue
		}
		purged += len(items)
		h.deleteFilesAsync(userID, items)
	}
	return purged, nil
}

// refreshProcessingBacklog publishes queue depth gauges and emits a warning
// event once pending/failed rows cross the alert thresholds.
func refreshProcessingBacklog(pending, failed int64) {
	metrics.Default.SetGauge("prism_media_processing_pending", pending)
	metrics.Default.SetGauge("prism_media_processing_failed", failed)
	if pending >= processingPendingAlertThreshold || failed >= processingFailedAlertThreshold {
		metrics.Default.Inc("prism_media_processing_backlog_alerts_total")
		slog.Warn("processing backlog high",
			"event", "processing_backlog_high",
			"pending", pending,
			"failed", failed,
			"pending_threshold", processingPendingAlertThreshold,
			"failed_threshold", processingFailedAlertThreshold,
		)
	}
}

// RequeuePendingProcessing scans every user for media whose async
// post-processing (thumbnail + metadata) was interrupted or never started, and
// schedules it again under the same bounded pool as uploads. Returns the number
// of rows queued. It is safe to call periodically: stale jobs are marked failed
// by their worker on a permanent error, so they are not retried forever.
func (h *Handler) RequeuePendingProcessing(ctx context.Context) (int, error) {
	if h.svc == nil || h.svc.globalDB == nil {
		return 0, fmt.Errorf("global db not configured")
	}
	rows, err := h.svc.globalDB.QueryContext(ctx, `SELECT id FROM users ORDER BY id`)
	if err != nil {
		return 0, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()
	var userIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, fmt.Errorf("scan user: %w", err)
		}
		userIDs = append(userIDs, id)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("iterate users: %w", err)
	}

	staleBefore := time.Now().Add(-processingStaleAfter).UnixMilli()
	now := time.Now().Unix()
	queued := 0
	failedUsers := 0
	var pendingBacklog, failedBacklog int64
	for _, userID := range userIDs {
		select {
		case <-ctx.Done():
			return queued, ctx.Err()
		default:
		}
		tdb, err := h.svc.pool.Get(ctx, userID)
		if err != nil {
			failedUsers++
			slog.Warn("processing requeue failed",
				"event", "processing_requeue_user_failed",
				"user_id", userID,
				"stage", "tenant_connect",
				"error", err.Error(),
			)
			continue
		}
		var userPending, userFailed int64
		if err := tdb.QueryRowContext(ctx, `SELECT
				COUNT(*) FILTER (WHERE transcode_status = 'pending'),
				COUNT(*) FILTER (WHERE transcode_status = 'failed')
			FROM media WHERE user_id = $1`, userID).Scan(&userPending, &userFailed); err != nil {
			slog.Warn("processing backlog count failed",
				"event", "processing_backlog_count_failed",
				"user_id", userID,
				"error", err.Error(),
			)
		} else {
			pendingBacklog += userPending
			failedBacklog += userFailed
		}
		qrows, err := tdb.QueryContext(ctx, `SELECT id, file_path, mime_type FROM media
			WHERE user_id = $1
			  AND (mime_type LIKE 'image/%' OR mime_type LIKE 'video/%')
			  AND (
				transcode_status IN ('pending', 'processing')
				OR (transcode_status IS NULL AND (width IS NULL OR height IS NULL))
			  )
			  AND (CASE WHEN updated_at < 100000000000 THEN updated_at * 1000 ELSE updated_at END) < $2
			ORDER BY created_at ASC
			LIMIT 100`,
			userID, staleBefore)
		if err != nil {
			tdb.Close()
			failedUsers++
			slog.Warn("processing requeue failed",
				"event", "processing_requeue_user_failed",
				"user_id", userID,
				"stage", "query",
				"error", err.Error(),
			)
			continue
		}
		type candidate struct {
			id       string
			filePath string
			mimeType string
		}
		var candidates []candidate
		for qrows.Next() {
			var c candidate
			if err := qrows.Scan(&c.id, &c.filePath, &c.mimeType); err != nil {
				slog.Warn("processing requeue scan failed",
					"event", "processing_requeue_scan_failed",
					"user_id", userID,
					"error", err.Error(),
				)
				break
			}
			candidates = append(candidates, c)
		}
		if err := qrows.Err(); err != nil {
			slog.Warn("processing requeue rows failed",
				"event", "processing_requeue_rows_failed",
				"user_id", userID,
				"error", err.Error(),
			)
		}
		qrows.Close()
		tdb.Close()

		for _, c := range candidates {
			if ctx.Err() != nil {
				return queued, ctx.Err()
			}
			// Off the request path: never wait for a slot. Any left-over row
			// stays pending and is picked up by the next maintenance pass.
			if !h.pool.tryAcquire() {
				refreshProcessingBacklog(pendingBacklog, failedBacklog)
				if failedUsers > 0 {
					return queued, fmt.Errorf("processing requeue failed for %d of %d users", failedUsers, len(userIDs))
				}
				return queued, nil
			}
			tdb, err := h.svc.pool.Get(ctx, userID)
			if err != nil {
				h.pool.release()
				failedUsers++
				slog.Warn("processing requeue failed",
					"event", "processing_requeue_user_failed",
					"user_id", userID,
					"stage", "claim_connect",
					"error", err.Error(),
				)
				continue
			}
			_, err = tdb.Exec(ctx,
				`UPDATE media SET transcode_status = 'pending', updated_at = $3 WHERE user_id = $1 AND id = $2`,
				userID, c.id, now)
			tdb.Close()
			if err != nil {
				h.pool.release()
				slog.Warn("processing requeue failed",
					"event", "processing_requeue_claim_failed",
					"user_id", userID,
					"media_id", c.id,
					"error", err.Error(),
				)
				continue
			}
			mediaPath, err := h.storage.ResolveUserMediaPath(userID, c.filePath)
			if err != nil {
				h.pool.release()
				slog.Warn("processing requeue failed",
					"event", "processing_requeue_resolve_failed",
					"user_id", userID,
					"media_id", c.id,
					"error", err.Error(),
				)
				continue
			}
			isVideo := strings.HasPrefix(c.mimeType, "video/")
			queued++
			h.schedulePostProcessing(userID, c.id, mediaPath, isVideo, "maintenance")
		}
	}
	refreshProcessingBacklog(pendingBacklog, failedBacklog)
	if failedUsers > 0 {
		return queued, fmt.Errorf("processing requeue failed for %d of %d users", failedUsers, len(userIDs))
	}
	return queued, nil
}
