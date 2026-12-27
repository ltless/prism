package media

import (
	"bytes"
	"context"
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
	"github.com/ltless/prism/internal/auth"
	mw "github.com/ltless/prism/internal/media"
	"golang.org/x/image/draw"
)

func (h *Handler) PeopleList(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	resp, err := h.svc.ListPeople(c.Request().Context(), claims.UserID, h.vaultMgr.Unlocked(c, claims.UserID))
	if err != nil {
		log.Printf("PeopleList error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, resp)
}

func (h *Handler) PersonGet(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	detail, err := h.svc.GetPerson(c.Request().Context(), claims.UserID, c.Param("id"), h.vaultMgr.Unlocked(c, claims.UserID))
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if err != nil {
		log.Printf("PersonGet error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, detail)
}

type personRenameBody struct {
	Name *string `json:"name"`
}

func (h *Handler) PersonRename(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	var body personRenameBody
	if err := c.Bind(&body); err != nil || body.Name == nil {
		return echo.NewHTTPError(http.StatusBadRequest, "name is required")
	}
	err = h.svc.RenamePerson(c.Request().Context(), claims.UserID, c.Param("id"), *body.Name)
	if errors.Is(err, ErrInvalidPersonName) {
		return echo.NewHTTPError(http.StatusBadRequest, "name must be 80 characters or fewer")
	}
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if err != nil {
		log.Printf("PersonRename error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, map[string]bool{"success": true})
}

type personMergeBody struct {
	SourceID string `json:"source_id"`
	TargetID string `json:"target_id"`
}

func (h *Handler) PersonMerge(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	var body personMergeBody
	if err := c.Bind(&body); err != nil || body.SourceID == "" || body.TargetID == "" || body.SourceID == body.TargetID {
		return echo.NewHTTPError(http.StatusBadRequest, "source_id and target_id must be different non-empty ids")
	}
	err = h.svc.MergePeople(c.Request().Context(), claims.UserID, body.SourceID, body.TargetID)
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if err != nil {
		log.Printf("PersonMerge error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "targetId": body.TargetID})
}

type personMediaBody struct {
	MediaID string `json:"media_id"`
}

func (h *Handler) PersonSplit(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	var body personMediaBody
	if err := c.Bind(&body); err != nil || body.MediaID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "media_id is required")
	}
	res, err := h.svc.SplitPersonMedia(c.Request().Context(), claims.UserID, c.Param("id"), body.MediaID)
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if errors.Is(err, ErrFaceNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "face not found")
	}
	if err != nil {
		log.Printf("PersonSplit error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":       true,
		"personId":      res.PersonID,
		"sourceDeleted": res.SourceDeleted,
	})
}

func (h *Handler) PersonRemove(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	var body personMediaBody
	if err := c.Bind(&body); err != nil || body.MediaID == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "media_id is required")
	}
	sourceDeleted, err := h.svc.RemovePersonMedia(c.Request().Context(), claims.UserID, c.Param("id"), body.MediaID)
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if errors.Is(err, ErrFaceNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "face not found")
	}
	if err != nil {
		log.Printf("PersonRemove error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success":       true,
		"sourceDeleted": sourceDeleted,
	})
}

func (h *Handler) PersonRecluster(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	if err := h.svc.ReclusterPeople(c.Request().Context(), claims.UserID); err != nil {
		log.Printf("PersonRecluster error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *Handler) PersonDelete(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	err = h.svc.DeletePerson(c.Request().Context(), claims.UserID, c.Param("id"))
	if errors.Is(err, ErrPersonNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "person not found")
	}
	if err != nil {
		log.Printf("PersonDelete error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) FaceCrop(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	rec, err := h.svc.GetFaceCropRecord(ctx, claims.UserID, c.Param("faceId"), h.vaultMgr.Unlocked(c, claims.UserID))
	if errors.Is(err, ErrFaceNotFound) {
		return echo.NewHTTPError(http.StatusNotFound, "face not found")
	}
	if err != nil {
		log.Printf("FaceCrop record error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	img, err := h.loadFaceCropSource(ctx, claims.UserID, rec.FilePath, rec)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return echo.NewHTTPError(http.StatusNotFound, "face image not found")
		}
		log.Printf("FaceCrop decode error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	data, err := renderFaceCropJPEG(img, rec, 256)
	if err != nil {
		log.Printf("FaceCrop render error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	c.Response().Header().Set("Cache-Control", "private, max-age=86400")
	return c.Blob(http.StatusOK, "image/jpeg", data)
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
