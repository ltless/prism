package media

import (
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/webp"
	_ "image/gif"
	_ "image/png"

	"golang.org/x/image/draw"

	"github.com/google/uuid"
)

const thumbMaxWidth = 300

// GenerateThumbnailForFile creates the thumbnail for a stored media file,
// dispatching by extension, then stores it with the same envelope as originals.
// Called off the request path. Plaintext exists only in a temp file.
func (s *Storage) GenerateThumbnailForFile(userID, mediaPath string) error {
	decrypted, err := s.OpenDecryptedTemp(mediaPath)
	if err != nil {
		return fmt.Errorf("decrypt for thumbnail: %w", err)
	}
	defer decrypted.Close()
	return s.GenerateThumbnailForPlaintext(userID, mediaPath, decrypted.Name())
}

// GenerateThumbnailForPlaintext creates the thumbnail using an already
// decrypted plaintext copy (plaintextPath) of mediaPath. Lets callers that
// also need metadata/ffprobe decrypt the file only once.
func (s *Storage) GenerateThumbnailForPlaintext(userID, mediaPath, plaintextPath string) error {
	ext := strings.ToLower(filepath.Ext(mediaPath))
	hash := strings.TrimSuffix(filepath.Base(mediaPath), ext)
	thumbDir := s.thumbDir(userID)
	if err := os.MkdirAll(thumbDir, 0755); err != nil {
		return fmt.Errorf("create thumb dir: %w", err)
	}

	// The .jpg suffix matters: ffmpeg picks its muxer from the output
	// extension, so a bare temp name fails every video/HEIC thumbnail.
	plain, err := os.CreateTemp("", "prism-thumb-*.jpg")
	if err != nil {
		return fmt.Errorf("create thumb temp: %w", err)
	}
	plainPath := plain.Name()
	plain.Close()
	_ = os.Chmod(plainPath, 0600)
	defer ShredAndRemove(plainPath)

	imageExts := map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true}
	videoExts := map[string]bool{".mp4": true, ".mov": true, ".webm": true}
	// HEIC/HEIF are accepted at upload but have no Go stdlib decoder, so they
	// go through ffmpeg like video does.
	heifExts := map[string]bool{".heic": true, ".heif": true}
	switch {
	case imageExts[ext]:
		err = generateThumbnailFromFile(plaintextPath, plainPath)
	case heifExts[ext]:
		err = GenerateImageThumbnailViaFFmpeg(plaintextPath, plainPath)
	case videoExts[ext]:
		err = GenerateVideoThumbnail(plaintextPath, plainPath)
	default:
		err = fmt.Errorf("unsupported thumbnail ext: %s", ext)
	}
	if err != nil {
		return err
	}
	return encryptFile(s.masterKey, plainPath, filepath.Join(thumbDir, hash+".jpg"))
}

// encryptFile writes the envelope form of srcPath to dstPath via a temp rename.
func encryptFile(mk *MasterKey, srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	tmpPath := filepath.Join(filepath.Dir(dstPath), "."+uuid.NewString()+".tmp")
	dst, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	if err := mk.EncryptToFile(dst, src); err != nil {
		dst.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := dst.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := ReplaceFile(tmpPath, dstPath); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

func generateThumbnailFromFile(path, outputPath string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open image: %w", err)
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return fmt.Errorf("decode image config: %w", err)
	}
	if err := validateImageDimensions(cfg.Width, cfg.Height); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek image: %w", err)
	}

	src, _, err := image.Decode(f)
	if err != nil {
		return fmt.Errorf("decode image: %w", err)
	}

	bounds := src.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	newW, newH := w, h
	if w > thumbMaxWidth {
		newW = thumbMaxWidth
		newH = h * thumbMaxWidth / w
	}

	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)

	out, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("create thumbnail: %w", err)
	}
	defer out.Close()

	return jpeg.Encode(out, dst, &jpeg.Options{Quality: 80})
}
