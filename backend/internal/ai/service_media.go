package ai

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	mediaS "github.com/ltless/prism/internal/media"
)

// storedAbsPath resolves a media row's file_path to an absolute path under the
// tenant's media directory.
func (s *Service) storedAbsPath(userID, filePath string) (string, error) {
	absPath := filePath
	if !filepath.IsAbs(absPath) {
		if s.storage == nil {
			return "", errors.New("media storage not configured")
		}
		absPath = filepath.Join(s.storage.MediaDir(userID), filePath)
	}
	if resolved, err := filepath.Abs(absPath); err == nil {
		absPath = resolved
	}
	return absPath, nil
}

// decodeStoredImage decrypts the media file to a temp plaintext copy and
// decodes it. HEIC/HEIF/AVIF fall back to ffmpeg (400px JPEG) when available.
func (s *Service) decodeStoredImage(userID, filePath string) (image.Image, error) {
	absPath, err := s.storedAbsPath(userID, filePath)
	if err != nil {
		return nil, err
	}
	dec, err := s.storage.OpenDecryptedTemp(absPath)
	if err != nil {
		return nil, fmt.Errorf("decrypt media: %w", err)
	}
	defer dec.Close()

	img, err := DecodeImage(dec.Name())
	if err == nil {
		return img, nil
	}
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".heic", ".heif", ".avif":
	default:
		return nil, err
	}
	tmp, terr := os.CreateTemp("", "prism-ai-*.jpg")
	if terr != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer mediaS.ShredAndRemove(tmpPath)
	if ferr := mediaS.GenerateImageThumbnailViaFFmpeg(dec.Name(), tmpPath); ferr != nil {
		return nil, fmt.Errorf("%v (ffmpeg fallback: %w)", err, ferr)
	}
	img, err = DecodeImage(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("decode ffmpeg fallback: %w", err)
	}
	return img, nil
}
