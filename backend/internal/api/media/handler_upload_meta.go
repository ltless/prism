package media

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"time"

	mw "github.com/ltless/prism/internal/media"
	"github.com/ltless/prism/internal/metrics"
)

const (
	processingPending    = "pending"
	processingProcessing = "processing"
	processingDone       = "done"
	processingFailed     = "failed"
)

var errNoVideoDimensions = fmt.Errorf("no video dimensions")

func (h *Handler) setProcessingStatus(userID, mediaID, status string) {
	if err := h.svc.Update(context.Background(), userID, mediaID, map[string]interface{}{"transcode_status": status}); err != nil {
		log.Printf("async processing status update (%s): %v", status, err)
	}
}

func recordProcessingStarted(kind, userID, mediaID, requestID string) time.Time {
	started := time.Now()
	slog.Info("media processing started",
		"event", "media_processing_started",
		"kind", kind,
		"user_id", userID,
		"media_id", mediaID,
		"request_id", requestID,
	)
	return started
}

func recordProcessingFinished(kind, userID, mediaID, requestID, status string, started time.Time, err error) {
	attrs := []any{
		"event", "media_processing_finished",
		"kind", kind,
		"user_id", userID,
		"media_id", mediaID,
		"request_id", requestID,
		"status", status,
		"duration_ms", time.Since(started).Milliseconds(),
	}
	if err != nil {
		attrs = append(attrs, "error", err.Error())
		slog.Warn("media processing finished", attrs...)
	} else {
		slog.Info("media processing finished", attrs...)
	}
	metrics.Default.Inc(`prism_media_processing_total{status="` + status + `"}`)
}

func logProcessingStageFailure(event, kind, userID, mediaID, requestID, stage string, err error) {
	if err == nil {
		return
	}
	slog.Warn(event,
		"kind", kind,
		"user_id", userID,
		"media_id", mediaID,
		"request_id", requestID,
		"stage", stage,
		"error", err.Error(),
	)
}

// processImageMetadataAsync generates the thumbnail and extracts EXIF off the
// request path. The encrypted file is decrypted to one temp copy that both
// steps share. Failures are marked as failed so the item stays retryable; the
// media row still exists and the grid falls back to the placeholder until a
// retry/janitor run succeeds.
func (h *Handler) processImageMetadataAsync(userID, mediaID, mediaPath, requestID string) {
	started := recordProcessingStarted("image", userID, mediaID, requestID)
	h.setProcessingStatus(userID, mediaID, processingProcessing)
	decrypted, err := h.storage.OpenDecryptedTemp(mediaPath)
	if err != nil {
		logProcessingStageFailure("media processing failed", "image", userID, mediaID, requestID, "decrypt", err)
		h.setProcessingStatus(userID, mediaID, processingFailed)
		recordProcessingFinished("image", userID, mediaID, requestID, processingFailed, started, err)
		return
	}
	defer decrypted.Close()

	thumbErr := h.storage.GenerateThumbnailForPlaintext(userID, mediaPath, decrypted.Name())
	logProcessingStageFailure("media processing thumbnail failed", "image", userID, mediaID, requestID, "thumbnail", thumbErr)

	meta, err := mw.ExtractImageMetadataFromReader(decrypted)
	if err != nil {
		logProcessingStageFailure("media processing failed", "image", userID, mediaID, requestID, "metadata", err)
		h.setProcessingStatus(userID, mediaID, processingFailed)
		recordProcessingFinished("image", userID, mediaID, requestID, processingFailed, started, err)
		return
	}

	status := processingDone
	var finalErr error
	if thumbErr != nil {
		status = processingFailed
		finalErr = thumbErr
	}
	updates := map[string]interface{}{"transcode_status": status}
	if meta.Width > 0 {
		updates["width"] = meta.Width
		updates["height"] = meta.Height
	}
	if meta.CapturedAt != nil {
		updates["captured_at"] = *meta.CapturedAt
	}
	if len(meta.ExifData) > 0 || len(meta.Palette) > 0 {
		if len(meta.Palette) > 0 {
			if meta.ExifData == nil {
				meta.ExifData = make(map[string]interface{})
			}
			meta.ExifData["palette"] = meta.Palette
		}
		if b, err := json.Marshal(meta.ExifData); err == nil {
			updates["metadata"] = sanitizeMetadata(string(b))
		}
	}
	if err := h.svc.Update(context.Background(), userID, mediaID, updates); err != nil {
		log.Printf("async metadata update: %v", err)
		recordProcessingFinished("image", userID, mediaID, requestID, processingFailed, started, err)
		return
	}
	recordProcessingFinished("image", userID, mediaID, requestID, status, started, finalErr)
}

// processVideoMetadataAsync extracts video metadata + thumbnail and settles
// the async processing status (pending -> processing -> done/failed). The
// plaintext temp is decrypted once and shared by thumbnail generation and
// ffprobe.
func (h *Handler) processVideoMetadataAsync(userID, mediaID, mediaPath, requestID string) {
	started := recordProcessingStarted("video", userID, mediaID, requestID)
	h.setProcessingStatus(userID, mediaID, processingProcessing)
	updates := map[string]interface{}{}

	decrypted, err := h.storage.OpenDecryptedTemp(mediaPath)
	if err != nil {
		logProcessingStageFailure("media processing failed", "video", userID, mediaID, requestID, "decrypt", err)
		h.setProcessingStatus(userID, mediaID, processingFailed)
		recordProcessingFinished("video", userID, mediaID, requestID, processingFailed, started, err)
		return
	}
	defer decrypted.Close()

	thumbErr := h.storage.GenerateThumbnailForPlaintext(userID, mediaPath, decrypted.Name())
	logProcessingStageFailure("media processing thumbnail failed", "video", userID, mediaID, requestID, "thumbnail", thumbErr)
	meta, err := mw.ExtractVideoMetadata(decrypted.Name())
	if err != nil || meta.Width <= 0 || meta.Height <= 0 {
		if err != nil {
			logProcessingStageFailure("media processing failed", "video", userID, mediaID, requestID, "metadata", err)
		} else {
			err = errNoVideoDimensions
			logProcessingStageFailure("media processing failed", "video", userID, mediaID, requestID, "metadata", err)
		}
		h.setProcessingStatus(userID, mediaID, processingFailed)
		recordProcessingFinished("video", userID, mediaID, requestID, processingFailed, started, err)
		return
	}
	updates["width"] = meta.Width
	updates["height"] = meta.Height
	updates["duration"] = meta.Duration
	md := map[string]interface{}{
		"codec":  meta.Codec,
		"width":  meta.Width,
		"height": meta.Height,
	}
	if b, err := json.Marshal(md); err == nil {
		updates["metadata"] = sanitizeMetadata(string(b))
	}
	status := processingDone
	var finalErr error
	if thumbErr != nil {
		status = processingFailed
		finalErr = thumbErr
	}
	updates["transcode_status"] = status

	if err := h.svc.Update(context.Background(), userID, mediaID, updates); err != nil {
		log.Printf("async video metadata update: %v", err)
		recordProcessingFinished("video", userID, mediaID, requestID, processingFailed, started, err)
		return
	}
	recordProcessingFinished("video", userID, mediaID, requestID, status, started, finalErr)
}
