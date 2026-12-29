package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/labstack/echo/v4"
	mw "github.com/ltless/prism/internal/media"
	"github.com/ltless/prism/internal/metrics"
	appmw "github.com/ltless/prism/internal/middleware"
)

const maxUploadSize = 200 << 20 // 200MB

// streamedUpload is the result of streaming an upload body to a temp file:
// content hash, byte size, and the temp path (caller must remove it).
type streamedUpload struct {
	hash     string
	filename string
	size     int64
	tmpPath  string
}

// streamUploadToTemp validates magic bytes and streams the multipart file to
// a temp file while hashing it — bounded memory, single pass.
func (h *Handler) streamUploadToTemp(file multipart.File, header *multipart.FileHeader) (*streamedUpload, error) {
	ext := strings.ToLower(filepath.Ext(header.Filename))

	// Stream to temp file while hashing; only the first 512 bytes are kept
	// in memory for magic-byte validation.
	headBuf := make([]byte, 512)
	n, err := io.ReadFull(file, headBuf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, echo.NewHTTPError(http.StatusInternalServerError, "read file failed")
	}
	head := headBuf[:n]

	if err := h.storage.ValidateUpload(head, ext); err != nil {
		return nil, echo.NewHTTPError(http.StatusUnsupportedMediaType, err.Error())
	}

	tmp, err := os.CreateTemp("", "prism-upload-*")
	if err != nil {
		return nil, echo.NewHTTPError(http.StatusInternalServerError, "temp file failed")
	}
	tmpPath := tmp.Name()
	// 0600: the temp file holds plaintext upload bytes until encrypted storage.
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		mw.ShredAndRemove(tmpPath)
		return nil, echo.NewHTTPError(http.StatusInternalServerError, "temp file failed")
	}

	hasher := sha256.New()
	size, err := io.Copy(tmp, io.TeeReader(io.MultiReader(bytes.NewReader(head), io.LimitReader(file, maxUploadSize+1-int64(n))), hasher))
	if err != nil {
		tmp.Close()
		mw.ShredAndRemove(tmpPath)
		return nil, echo.NewHTTPError(http.StatusInternalServerError, "save failed")
	}
	tmp.Close()
	if size > maxUploadSize {
		mw.ShredAndRemove(tmpPath)
		return nil, echo.NewHTTPError(http.StatusRequestEntityTooLarge, "file too large (max 200MB)")
	}

	hash := fmt.Sprintf("%x", hasher.Sum(nil))
	return &streamedUpload{hash: hash, filename: hash + ext, size: size, tmpPath: tmpPath}, nil
}

// duplicateUploadResponse builds the success response for an upload that
// resolved to an existing hash (nothing new was written).
func duplicateUploadResponse(up *streamedUpload, isVideo bool) map[string]interface{} {
	return map[string]interface{}{
		"success":         true,
		"isDuplicate":     true,
		"filename":        up.filename,
		"mediaId":         "",
		"isVideo":         isVideo,
		"transcodeStatus": "skipped",
	}
}

// storeUploadFile persists the streamed temp file into the user's media dir.
func (h *Handler) storeUploadFile(userID string, up *streamedUpload) (string, error) {
	tmpFile, err := os.Open(up.tmpPath)
	if err != nil {
		return "", echo.NewHTTPError(http.StatusInternalServerError, "temp file failed")
	}
	defer tmpFile.Close()

	_, mediaPath, _, err := h.storage.SaveFileFromReader(userID, tmpFile, up.filename)
	if err != nil {
		log.Printf("SaveFile error: %v", err)
		return "", internalError("storeUploadFile", err)
	}
	return mediaPath, nil
}

// uploadMeta derives the stored mimeType, display title and video flag from
// the file extension. The extension has already been validated against magic
// bytes by streamUploadToTemp (ValidateUpload), so it is trustworthy; the
// client-supplied multipart Content-Type is intentionally ignored because an
// attacker can send an .mp4 as image/jpeg and get the wrong mimeType/isVideo.
func uploadMeta(filename string) (mimeType, title string, isVideo bool) {
	ext := strings.ToLower(filepath.Ext(filename))
	mimeType = mw.MimeTypeForExt(ext)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	title = strings.TrimSuffix(filename, filepath.Ext(filename))
	if title == "" {
		title = filename
	}
	isVideo = strings.HasPrefix(mimeType, "video/")
	return mimeType, title, isVideo
}

// schedulePostProcessing hands the reserved pool slot to the background
// metadata/thumbnail job and starts it. The caller must have acquired the
// slot and must NOT release it afterward — the goroutine releases it.
func (h *Handler) schedulePostProcessing(userID, mediaID, mediaPath string, isVideo bool, requestID string) {
	go func() {
		defer h.pool.release()
		if isVideo {
			h.processVideoMetadataAsync(userID, mediaID, mediaPath, requestID)
		} else {
			h.processImageMetadataAsync(userID, mediaID, mediaPath, requestID)
		}
	}()
}

func (h *Handler) Upload(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}

	if c.Request().ContentLength > maxUploadSize {
		metrics.Default.Inc("prism_uploads_failed_total")
		return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "file too large (max 200MB)")
	}

	// Reserve a post-processing slot before doing any work. If the pool is
	// saturated the request waits briefly, then sheds with 503 rather than
	// spawning unbounded background CPU (see F2). The slot is handed to the
	// background job on success and released here on every early return.
	if !h.pool.acquire() {
		metrics.Default.Inc("prism_processing_shed_total")
		return echo.NewHTTPError(http.StatusServiceUnavailable, "processing queue full, try again shortly")
	}
	slotReleased := false
	defer func() {
		if !slotReleased {
			h.pool.release()
		}
	}()

	file, header, err := c.Request().FormFile("file")
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "no file uploaded")
	}
	defer file.Close()

	up, err := h.streamUploadToTemp(file, header)
	if err != nil {
		return err
	}
	defer mw.ShredAndRemove(up.tmpPath)

	mimeType, title, isVideo := uploadMeta(header.Filename)

	// Skip the write entirely if the hash is already in the DB. The UNIQUE
	// constraint on hash is the final authority; this is an optimisation that
	// avoids orphan files on disk. A HashExists failure must not be treated as
	// "not a duplicate" — fail the request instead of risking a double write.
	exists, err := h.svc.HashExists(c.Request().Context(), claims.UserID, up.hash)
	if err != nil {
		log.Printf("HashExists error: %v", err)
		return internalError("Upload", err)
	}
	if exists {
		return c.JSON(http.StatusOK, duplicateUploadResponse(up, isVideo))
	}

	mediaPath, err := h.storeUploadFile(claims.UserID, up)
	if err != nil {
		return err
	}

	// ponytail: EXIF + thumbnail generation moved off the request path — the
	// client already tolerates late metadata (UI polls / refreshes, thumbnail
	// 404s fall back to placeholder until it appears). If users need instant
	// thumbs, move only thumbnail generation back inline.
	initialStatus := processingPending
	item, isDup, err := h.svc.CreateWithinQuota(c.Request().Context(), claims.UserID, "", up.filename, title, mimeType, up.hash, up.size, nil, nil, nil, nil, nil, &initialStatus)
	if err != nil {
		// The file is already on disk; remove it if the row didn't land.
		h.deleteFileLogged(claims.UserID, up.filename)
		metrics.Default.Inc("prism_uploads_failed_total")
		if errors.Is(err, ErrQuotaExceeded) {
			return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "storage quota exceeded")
		}
		log.Printf("MediaCreate error: %v", err)
		return internalError("Upload", err)
	}
	if isDup {
		h.deleteFileLogged(claims.UserID, up.filename)
		metrics.Default.Inc("prism_uploads_total")
		return c.JSON(http.StatusOK, duplicateUploadResponse(up, isVideo))
	}

	metrics.Default.Inc("prism_uploads_total")
	metrics.Default.Add("prism_upload_bytes_total", up.size)

	h.svc.EnqueueAI(context.Background(), claims.UserID, item.ID)

	slotReleased = true
	h.schedulePostProcessing(claims.UserID, item.ID, mediaPath, isVideo, appmw.RequestIDFromContext(c))
	return c.JSON(http.StatusOK, map[string]interface{}{
		"success":         true,
		"isDuplicate":     false,
		"filename":        up.filename,
		"mediaId":         item.ID,
		"isVideo":         isVideo,
		"transcodeStatus": processingPending,
	})
}

// regenerateThumbnail rebuilds the thumbnail after a file's bytes change in
// place. Runs in the background under the shared processing pool; skips (and
// logs) when the pool is saturated so the save response is never delayed.
func (h *Handler) regenerateThumbnail(userID, mediaPath string) {
	if !h.pool.tryAcquire() {
		log.Printf("thumbnail regen skipped, pool saturated: %s", mediaPath)
		return
	}
	go func() {
		defer h.pool.release()
		if err := h.storage.GenerateThumbnailForFile(userID, mediaPath); err != nil {
			log.Printf("async thumbnail regen: %v", err)
		}
	}()
}
