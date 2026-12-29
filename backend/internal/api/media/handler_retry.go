package media

import (
	"log"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/ltless/prism/internal/metrics"
	appmw "github.com/ltless/prism/internal/middleware"
)

// RetryProcessing lets a user manually requeue an image/video whose async
// thumbnail/metadata job ended in the failed state. The row returns to
// pending while the background worker runs again under the shared pool.
func (h *Handler) RetryProcessing(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}

	id := c.Param("id")
	item, err := h.svc.Get(c.Request().Context(), claims.UserID, id)
	if err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "media not found")
	}
	if item.IsVault && !h.vaultMgr.Unlocked(c, claims.UserID) {
		return echo.NewHTTPError(http.StatusNotFound, "media not found")
	}
	isVideo := strings.HasPrefix(item.MimeType, "video/")
	if !isVideo && !strings.HasPrefix(item.MimeType, "image/") {
		return echo.NewHTTPError(http.StatusBadRequest, "only image and video media can be retried")
	}
	if item.TranscodeStatus == nil || *item.TranscodeStatus != processingFailed {
		return echo.NewHTTPError(http.StatusConflict, "media processing is not in failed state")
	}

	mediaPath, err := h.storage.ResolveUserMediaPath(claims.UserID, item.FilePath)
	if err != nil {
		log.Printf("RetryProcessing resolve path: %v", err)
		return internalError("RetryProcessing", err)
	}
	if !h.pool.tryAcquire() {
		metrics.Default.Inc("prism_processing_shed_total")
		return echo.NewHTTPError(http.StatusServiceUnavailable, "processing queue full, try again shortly")
	}
	if err := h.svc.Update(c.Request().Context(), claims.UserID, id, map[string]interface{}{
		"transcode_status": processingPending,
	}); err != nil {
		h.pool.release()
		return internalError("RetryProcessing", err)
	}

	h.audit.Event(c.Request().Context(), claims.UserID, "retry_media_processing", item.ID, true, c.RealIP(), "")
	h.schedulePostProcessing(claims.UserID, item.ID, mediaPath, isVideo, appmw.RequestIDFromContext(c))
	return c.JSON(http.StatusOK, map[string]interface{}{
		"success":         true,
		"transcodeStatus": processingPending,
	})
}
