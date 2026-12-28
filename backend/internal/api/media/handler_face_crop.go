package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/ltless/prism/internal/ai"
	mw "github.com/ltless/prism/internal/media"
	"golang.org/x/image/draw"
)

func (h *Handler) FaceCrop(c echo.Context) error {
	claims, err := requireClaims(c)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	faceID := c.Param("faceId")
	rec, err := h.svc.GetFaceCropRecord(ctx, claims.UserID, faceID, h.vaultMgr.Unlocked(c, claims.UserID))
	if errors.Is(err, ErrFaceNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "face not found")
	}
	if err != nil {
		log.Printf("FaceCrop record error: %v", err)
		return internalError("FaceCrop", err)
	}

	// ETag depends only on what the crop is rendered from: the face row id and
	// bbox. Visibility (trash/vault) is resolved above, so a trashed or
	// locked-vault face still 404s before a cached copy could be revalidated.
	etag := faceCropETag(faceID, rec)
	c.Response().Header().Set("ETag", etag)
	if matchesIfNoneMatch(c.Request().Header.Get("If-None-Match"), etag) {
		return c.NoContent(http.StatusNotModified)
	}

	img, err := h.loadFaceCropSource(ctx, claims.UserID, rec.FilePath, rec)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return echo.NewHTTPError(http.StatusNotFound, "face image not found")
		}
		log.Printf("FaceCrop decode error: %v", err)
		return internalError("FaceCrop", err)
	}
	data, err := renderFaceCropJPEG(img, rec, 256)
	if err != nil {
		log.Printf("FaceCrop render error: %v", err)
		return internalError("FaceCrop", err)
	}
	c.Response().Header().Set("Cache-Control", "private, max-age=86400")
	return c.Blob(http.StatusOK, "image/jpeg", data)
}

// faceCropETag derives a stable validator from the face row and its normalized
// bbox. Media id is included so a re-index that reuses the face id with a new
// file busts the cache.
func faceCropETag(faceID string, rec *FaceCropRecord) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%.6f|%.6f|%.6f|%.6f",
		faceID, rec.MediaID, rec.BBoxX, rec.BBoxY, rec.BBoxW, rec.BBoxH)))
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// matchesIfNoneMatch handles the weak/strong and comma-list forms of
// If-None-Match, plus the "*" wildcard.
func matchesIfNoneMatch(header, etag string) bool {
	if header == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || candidate == etag || strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
	}
	return false
}

func (h *Handler) loadFaceCropSource(ctx context.Context, userID, filePath string, rec *FaceCropRecord) (image.Image, error) {
	// Avatars are requested in bulk by the People grid, so prefer the small
	// plaintext thumbnail. If its face region is too small to upscale cleanly,
	// fall back to the full original for a sharper crop.
	if data, err := h.storage.LoadThumbnailForMedia(userID, filePath); err == nil {
		if img, derr := jpeg.Decode(bytes.NewReader(data)); derr == nil {
			b := img.Bounds()
			facePx := math.Max(float64(rec.BBoxW)*float64(b.Dx()), float64(rec.BBoxH)*float64(b.Dy()))
			if facePx >= 96 {
				return img, nil
			}
		}
	}

	// Decrypting originals is expensive (H-05); wait for a serve slot so an
	// avatar flood cannot bypass the per-user concurrency bound.
	if err := h.serveLimit.acquire(ctx, userID); err != nil {
		return nil, err
	}
	defer h.serveLimit.release(userID)

	// Same path-traversal/symlink guard as other media file readers.
	absPath, err := h.storage.ResolveUserMediaPath(userID, filePath)
	if err != nil {
		return nil, err
	}
	dec, err := h.storage.OpenDecryptedTemp(absPath)
	if err != nil {
		return nil, err
	}
	defer dec.Close()

	img, err := ai.DecodeImage(dec.Name())
	if err == nil {
		return img, nil
	}
	ext := strings.ToLower(filepath.Ext(filePath))
	if ext != ".heic" && ext != ".heif" && ext != ".avif" {
		return nil, err
	}
	tmp, terr := os.CreateTemp("", "prism-face-*.jpg")
	if terr != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer mw.ShredAndRemove(tmpPath)
	if ferr := mw.GenerateImageThumbnailViaFFmpeg(dec.Name(), tmpPath); ferr != nil {
		return nil, fmt.Errorf("%v (ffmpeg fallback: %w)", err, ferr)
	}
	img, err = ai.DecodeImage(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("decode ffmpeg fallback: %w", err)
	}
	return img, nil
}

func renderFaceCropJPEG(img image.Image, rec *FaceCropRecord, size int) ([]byte, error) {
	b := img.Bounds()
	w := float64(b.Dx())
	h := float64(b.Dy())
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("invalid image dimensions")
	}
	cx := (float64(rec.BBoxX) + float64(rec.BBoxW)/2) * w
	cy := (float64(rec.BBoxY) + float64(rec.BBoxH)/2) * h
	fw := float64(rec.BBoxW) * w
	fh := float64(rec.BBoxH) * h
	side := math.Max(fw, fh) * 1.7
	if side < 1 {
		side = 1
	}
	if side > w {
		side = w
	}
	if side > h {
		side = h
	}
	x0 := clampFloat(cx-side/2, 0, w-side)
	y0 := clampFloat(cy-side/2, 0, h-side)
	rx0 := int(math.Floor(x0))
	ry0 := int(math.Floor(y0))
	rx1 := int(math.Ceil(x0 + side))
	ry1 := int(math.Ceil(y0 + side))
	if rx0 < 0 {
		rx0 = 0
	}
	if ry0 < 0 {
		ry0 = 0
	}
	if rx1 > int(w) {
		rx1 = int(w)
	}
	if ry1 > int(h) {
		ry1 = int(h)
	}
	if rx1 <= rx0 || ry1 <= ry0 {
		return nil, fmt.Errorf("empty crop rect")
	}
	srcRect := image.Rect(b.Min.X+rx0, b.Min.Y+ry0, b.Min.X+rx1, b.Min.Y+ry1)
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, srcRect, draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
