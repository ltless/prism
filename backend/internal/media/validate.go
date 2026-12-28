package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
)

// MimeTypeForExt returns the content type for a validated upload extension,
// or "" when the extension is unknown.
func MimeTypeForExt(ext string) string {
	return mimeTypes[strings.ToLower(ext)]
}

// mimeTypes maps file extensions to content types for ServeFile.
// Defined at package level to avoid rebuilding on every request.
var mimeTypes = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".heic": "image/heic",
	".heif": "image/heif",
	".mp4":  "video/mp4",
	".mov":  "video/quicktime",
	".webm": "video/webm",
}

// AllowedExtensions is the allowlist of accepted upload extensions.
var AllowedExtensions = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true,
	".webp": true, ".heic": true, ".heif": true,
	".mp4": true, ".mov": true, ".webm": true,
}

// magicSignatures maps extension to required leading bytes.
// HEIF and mp4/mov are validated structurally (ISO BMFF) in ValidateUpload.
// heifBrands are the ftyp major_brand values accepted for .heic/.heif
// (HEIF/HEVC + AVIF + MIAF base brands).
var heifBrands = map[string]bool{
	"heic": true, "heix": true, "hevc": true, "hevx": true,
	"mif1": true, "msf1": true, "hevm": true, "hevs": true,
	"avif": true, "avis": true,
}

var magicSignatures = map[string][]byte{
	".jpg":  {0xFF, 0xD8, 0xFF},
	".jpeg": {0xFF, 0xD8, 0xFF},
	".png":  {0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A},
	".gif":  {0x47, 0x49, 0x46, 0x38},
	".webp": {0x52, 0x49, 0x46, 0x46}, // "RIFF"; further check at offset 8 == "WEBP"
	".webm": {0x1A, 0x45, 0xDF, 0xA3}, // EBML
}

// ValidateUpload checks the extension allowlist and verifies magic bytes for
// the given extension. Returns nil if valid.
func (s *Storage) ValidateUpload(data []byte, ext string) error {
	ext = strings.ToLower(ext)
	if !AllowedExtensions[ext] {
		return fmt.Errorf("file type %s not allowed", ext)
	}
	if ext == ".mp4" || ext == ".mov" || ext == ".heic" || ext == ".heif" {
		return validateISOMMFF(data, ext)
	}
	sig, ok := magicSignatures[ext]
	if !ok || len(sig) == 0 {
		return nil // no magic check defined
	}
	if len(data) < len(sig) {
		return fmt.Errorf("file too small to validate")
	}
	if !bytes.Equal(data[:len(sig)], sig) {
		return fmt.Errorf("file content does not match extension %s", ext)
	}
	// WebP: confirm "WEBP" at offset 8.
	if ext == ".webp" && len(data) >= 12 && !bytes.Equal(data[8:12], []byte("WEBP")) {
		return fmt.Errorf("invalid webp file")
	}
	return nil
}

// validateISOMMFF checks ISO BMFF container files (mp4/mov/heic/heif) where
// the leading box size varies per device. HEIF adds an ftyp major_brand check.
func validateISOMMFF(data []byte, ext string) error {
	// ISO BMFF: leading 4 bytes are the box size (big-endian uint32) —
	// varies per device, so don't hardcode it. Sanity-check the range
	// (8..64 covers ftyp with major brand + minor + a few compat brands)
	// and confirm the box type at offset 4 is "ftyp".
	if len(data) < 8 {
		return fmt.Errorf("file too small to validate")
	}
	size := binary.BigEndian.Uint32(data[0:4])
	if size < 8 || size > 64 {
		return fmt.Errorf("implausible %s box size", ext)
	}
	if !bytes.Equal(data[4:8], []byte("ftyp")) {
		return fmt.Errorf("file content does not match extension %s", ext)
	}
	// HEIF: the ftyp major brand (offset 8). Restrict to known brands so a
	// JPEG with a fake .heic name is still rejected.
	if ext == ".heic" || ext == ".heif" {
		if len(data) < 12 {
			return fmt.Errorf("file too small to validate")
		}
		if !heifBrands[string(data[8:12])] {
			return fmt.Errorf("file content does not match extension %s", ext)
		}
	}
	return nil
}
