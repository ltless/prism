package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/ltless/prism/internal/audit"
	"github.com/ltless/prism/internal/auth"
	"github.com/ltless/prism/internal/db"
	"github.com/ltless/prism/internal/dbtest"
	"github.com/ltless/prism/internal/vault"
)

func encodeTestJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 100, G: 140, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

// newUploadMetaHandler wires a handler against a fresh tenant database and an
// auth-enabled Echo instance for endpoint tests.
func newUploadMetaHandler(t *testing.T) (*Handler, *echo.Echo, string) {
	t.Helper()
	sqlDB := dbtest.NewDB(t)
	if _, err := sqlDB.Exec(
		"INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"test-user", "testuser", "hash", "admin"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	pool := db.NewTenantPool(sqlDB)
	storage := newTestStorage(t.TempDir())
	svc := NewService(pool, nil)
	h := NewHandler(svc, storage, "test-nuke-token", vault.NewManager("test-secret"), audit.NewRecorder(nil))
	jwt := auth.NewJWTManager("test-secret")
	token, err := jwt.Generate("test-user", "testuser", "admin")
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	e := echo.New()
	e.Use(jwt.Middleware)
	return h, e, token
}

func createMediaItem(t *testing.T, h *Handler, filename, mimeType, hash, status string) string {
	t.Helper()
	item, dup, err := h.svc.Create(context.Background(), "test-user", "", filename, "Media "+hash,
		mimeType, hash, 1234, nil, nil, nil, nil, nil, &status)
	if err != nil || dup {
		t.Fatalf("create media %s: dup=%v err=%v", hash, dup, err)
	}
	return item.ID
}

func blockThumbnailDir(t *testing.T, h *Handler, userID string) string {
	t.Helper()
	thumbDir := h.storage.ThumbDir(userID)
	if err := os.MkdirAll(filepath.Dir(thumbDir), 0o755); err != nil {
		t.Fatalf("mkdir thumb parent: %v", err)
	}
	// A regular file where the thumbnails directory should be makes
	// os.MkdirAll fail and forces the thumbnail stage to error.
	if err := os.WriteFile(thumbDir, []byte("blocker"), 0o644); err != nil {
		t.Fatalf("write thumb blocker: %v", err)
	}
	return thumbDir
}

func waitForTranscodeStatus(t *testing.T, h *Handler, id, want string) *MediaItem {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := h.svc.Get(context.Background(), "test-user", id)
		if err != nil {
			t.Fatalf("get media: %v", err)
		}
		if got.TranscodeStatus != nil && *got.TranscodeStatus == want {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %q, got %v", want, got.TranscodeStatus)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestProcessImageMetadataAsync_MarksFailedWhenThumbnailFails(t *testing.T) {
	h, _, _ := newUploadMetaHandler(t)
	ctx := context.Background()

	filename, mediaPath, _, err := h.storage.SaveFileFromBytes("test-user", encodeTestJPEG(t), "broken-thumb.jpg")
	if err != nil {
		t.Fatalf("save file: %v", err)
	}
	id := createMediaItem(t, h, filename, "image/jpeg", "broken-thumb-hash", processingPending)
	thumbDir := blockThumbnailDir(t, h, "test-user")

	h.processImageMetadataAsync("test-user", id, mediaPath, "req-image-fail-1")

	got, err := h.svc.Get(ctx, "test-user", id)
	if err != nil {
		t.Fatalf("get media: %v", err)
	}
	if got.TranscodeStatus == nil || *got.TranscodeStatus != processingFailed {
		t.Fatalf("transcode status = %v, want failed", got.TranscodeStatus)
	}
	// Metadata extraction still succeeded even though the thumbnail failed.
	if got.Width == nil || *got.Width != 64 || got.Height == nil || *got.Height != 48 {
		t.Fatalf("dimensions = %v x %v, want 64x48", got.Width, got.Height)
	}
	if _, err := os.Stat(thumbDir); err != nil {
		t.Fatalf("blocker file should remain present: %v", err)
	}
}

func TestProcessVideoMetadataAsync_MarksFailedForInvalidVideo(t *testing.T) {
	h, _, _ := newUploadMetaHandler(t)

	filename, mediaPath, _, err := h.storage.SaveFileFromBytes("test-user", []byte("not-a-real-video"), "broken.mp4")
	if err != nil {
		t.Fatalf("save file: %v", err)
	}
	id := createMediaItem(t, h, filename, "video/mp4", "broken-video-hash", processingPending)
	blockThumbnailDir(t, h, "test-user")

	h.processVideoMetadataAsync("test-user", id, mediaPath, "req-video-fail-1")

	got, err := h.svc.Get(context.Background(), "test-user", id)
	if err != nil {
		t.Fatalf("get media: %v", err)
	}
	if got.TranscodeStatus == nil || *got.TranscodeStatus != processingFailed {
		t.Fatalf("transcode status = %v, want failed", got.TranscodeStatus)
	}
}

func TestRetryProcessing_RequeuesFailedItem(t *testing.T) {
	h, e, token := newUploadMetaHandler(t)
	e.POST("/api/v1/media/:id/retry-processing", h.RetryProcessing)

	filename, mediaPath, _, err := h.storage.SaveFileFromBytes("test-user", encodeTestJPEG(t), "retry-me.jpg")
	if err != nil {
		t.Fatalf("save file: %v", err)
	}
	id := createMediaItem(t, h, filename, "image/jpeg", "retry-me-hash", processingFailed)
	// Seed a failed processed item whose thumbnail is missing, then make the
	// retry path succeed by removing any blocker (none was created here).
	_ = mediaPath

	rec := testRequest(e, http.MethodPost, "/api/v1/media/"+id+"/retry-processing", token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	got := waitForTranscodeStatus(t, h, id, processingDone)
	if got.Width == nil || *got.Width != 64 || got.Height == nil || *got.Height != 48 {
		t.Fatalf("dimensions = %v x %v, want 64x48", got.Width, got.Height)
	}
	ext := filepath.Ext(filename)
	thumbPath := filepath.Join(h.storage.ThumbDir("test-user"), strings.TrimSuffix(filepath.Base(filename), ext)+".jpg")
	if _, err := os.Stat(thumbPath); err != nil {
		t.Fatalf("expected thumbnail at %s: %v", thumbPath, err)
	}
}

func TestRetryProcessing_RejectsNonFailedAndUnknownItems(t *testing.T) {
	h, e, token := newUploadMetaHandler(t)
	e.POST("/api/v1/media/:id/retry-processing", h.RetryProcessing)

	doneID := createMediaItem(t, h, "done.jpg", "image/jpeg", "done-hash", processingDone)
	if rec := testRequest(e, http.MethodPost, "/api/v1/media/"+doneID+"/retry-processing", token, "", ""); rec.Code != http.StatusConflict {
		t.Fatalf("retry done item status = %d, want 409: %s", rec.Code, rec.Body.String())
	}

	failedDocID := createMediaItem(t, h, "doc.pdf", "application/pdf", "doc-hash", processingFailed)
	if rec := testRequest(e, http.MethodPost, "/api/v1/media/"+failedDocID+"/retry-processing", token, "", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("retry non-image status = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	if rec := testRequest(e, http.MethodPost, "/api/v1/media/missing-id/retry-processing", token, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("retry unknown item status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}
