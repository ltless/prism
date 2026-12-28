package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"

	_ "golang.org/x/image/webp"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

// maxImagePixels caps the declared width*height of any image we decode.
// Go's decoders allocate roughly width*height*4 bytes, so a few-hundred-KB
// file can otherwise be used as a decompression bomb. 40 MP covers any real
// camera/phone photo with generous headroom.
const maxImagePixels = 40_000_000

// errImageTooLarge is returned when an image's declared dimensions exceed
// maxImagePixels, before any full decode is attempted.
var errImageTooLarge = errors.New("image dimensions exceed maximum allowed size")

// validateImageDimensions rejects zero/negative or oversized declared
// dimensions. Callers read these cheaply via image.DecodeConfig first.
func validateImageDimensions(width, height int) error {
	if width <= 0 || height <= 0 || int64(width)*int64(height) > maxImagePixels {
		return errImageTooLarge
	}
	return nil
}

type ImageMetadata struct {
	Width      int
	Height     int
	CapturedAt *int64
	ExifData   map[string]interface{}
	Palette    []string
}

func ExtractImageMetadata(data []byte) (*ImageMetadata, error) {
	return ExtractImageMetadataFromReader(bytes.NewReader(data))
}

// ExtractImageMetadataFromReader reads metadata straight from a seekable
// stream (e.g. a decrypted temp file) instead of materialising the whole
// image as a []byte in memory.
func ExtractImageMetadataFromReader(r io.ReadSeeker) (*ImageMetadata, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek image: %w", err)
	}
	cfg, _, err := image.DecodeConfig(r)
	if err != nil {
		return nil, fmt.Errorf("decode image config: %w", err)
	}
	if err := validateImageDimensions(cfg.Width, cfg.Height); err != nil {
		return nil, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek image: %w", err)
	}

	src, format, err := image.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	meta := &ImageMetadata{
		Width:    src.Bounds().Dx(),
		Height:   src.Bounds().Dy(),
		ExifData: make(map[string]interface{}),
	}

	if format == "jpeg" {
		if exif, capturedAt := parseJPEGEXIFReader(r); exif != nil {
			meta.ExifData = exif
			if capturedAt != nil {
				meta.CapturedAt = capturedAt
			}
		}
	}

	meta.Palette = extractPalette(src)

	return meta, nil
}

type ImageInfo struct {
	Width  int
	Height int
}

func GetImageInfo(data []byte) (*ImageInfo, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return &ImageInfo{Width: cfg.Width, Height: cfg.Height}, nil
}
