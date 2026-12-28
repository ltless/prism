package media

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
)

func (s *Storage) ServeFile(c echo.Context, userID, filePath string) error {
	mediaDir := s.mediaDir(userID)

	absPath, err := filepath.Abs(filepath.Join(mediaDir, filePath))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "resolve path")
	}
	mediaDir, err = filepath.Abs(mediaDir)
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "resolve media dir")
	}
	// Resolve symlinks on both sides before the containment check: a
	// symlink inside mediaDir pointing outside would pass a bare prefix
	// test. A missing target is not a security failure — the Stat below
	// turns it into a 404.
	if resolvedPath, perr := filepath.EvalSymlinks(absPath); perr == nil {
		if resolvedDir, derr := filepath.EvalSymlinks(mediaDir); derr == nil {
			absPath, mediaDir = resolvedPath, resolvedDir
		}
	}
	if !containedIn(absPath, mediaDir) {
		return echo.NewHTTPError(403, "forbidden")
	}

	f, err := os.Open(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return echo.NewHTTPError(404, "not found")
		}
		return echo.NewHTTPError(500, "open failed")
	}
	defer f.Close()

	// Decrypt on the fly, chunk by chunk. OpenDecryptStream validates the
	// envelope header up front so a corrupt/legacy file fails before any
	// response bytes are written; range requests then read only the 1 MiB
	// chunks that overlap the requested bytes. No plaintext temp file exists
	// at any point.
	stream, err := s.masterKey.NewDecryptStream(f)
	if err != nil {
		return echo.NewHTTPError(500, "decrypt failed")
	}
	size := stream.Size()

	contentType := MimeTypeForExt(filepath.Ext(absPath))
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	setMediaHeaders(c, contentType, "private, no-store")
	c.Response().Header().Set("Accept-Ranges", "bytes")

	rangeHeader := c.Request().Header.Get("Range")
	if rangeHeader != "" && strings.HasPrefix(contentType, "video/") {
		return serveRange(c, stream, contentType)
	}

	c.Response().Header().Set("Content-Length", strconv.FormatInt(size, 10))
	c.Response().WriteHeader(http.StatusOK)
	if c.Request().Method == http.MethodHead {
		return nil
	}
	if err := stream.WriteAll(c.Response()); err != nil {
		return fmt.Errorf("stream decrypted file: %w", err)
	}
	return nil
}

func serveRange(c echo.Context, stream *DecryptStream, contentType string) error {
	start, end, ok := parseByteRange(c.Request().Header.Get("Range"), stream.Size())
	if !ok {
		return echo.NewHTTPError(416, "invalid range")
	}

	length := end - start + 1
	c.Response().Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, stream.Size()))
	c.Response().Header().Set("Content-Length", strconv.FormatInt(length, 10))
	setMediaHeaders(c, contentType, "private, no-store")
	c.Response().WriteHeader(http.StatusPartialContent)
	if c.Request().Method == http.MethodHead {
		return nil
	}
	if err := stream.WriteRange(c.Response(), start, end); err != nil {
		return fmt.Errorf("stream range: %w", err)
	}
	return nil
}

// parseByteRange parses a single "bytes=..." range against size. Supports
// open-ended (bytes=N-), explicit (bytes=N-M) and suffix (bytes=-N) forms.
func parseByteRange(rangeHeader string, size int64) (start, end int64, ok bool) {
	parts := strings.SplitN(strings.TrimPrefix(rangeHeader, "bytes="), "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	if parts[0] == "" {
		// Suffix range: "bytes=-N" selects the final N bytes.
		n, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || n <= 0 || size == 0 {
			return 0, 0, false
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end = size - 1
	if parts[1] != "" {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start {
			return 0, 0, false
		}
		if end >= size {
			end = size - 1
		}
	}
	return start, end, true
}

func (s *Storage) ServeThumbnail(c echo.Context, userID, filename string) error {
	// Thumbnail names are plain basenames (<hash>.<ext>). Reject separators
	// explicitly so Windows-style paths behave like POSIX ones and can never
	// smuggle an absolute path past filepath.Clean/IsAbs.
	if strings.ContainsAny(filename, `/\`) {
		return echo.NewHTTPError(http.StatusForbidden, "forbidden")
	}
	ext := filepath.Ext(filename)
	hash := strings.TrimSuffix(filename, ext)
	thumbFilename := hash + ".jpg"

	thumbDir, err := filepath.Abs(s.thumbDir(userID))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "resolve thumb dir")
	}

	cleanName := filepath.Clean(thumbFilename)
	// Reject absolute paths or traversal components in the filename.
	if filepath.IsAbs(cleanName) || strings.Contains(cleanName, "..") {
		return echo.NewHTTPError(http.StatusForbidden, "forbidden")
	}

	absPath, err := filepath.Abs(filepath.Join(thumbDir, cleanName))
	if err != nil {
		return echo.NewHTTPError(http.StatusInternalServerError, "resolve path")
	}
	if !containedIn(absPath, thumbDir) {
		return echo.NewHTTPError(http.StatusForbidden, "forbidden")
	}

	// Thumbnails are small (<=300px JPEG), so decrypt them in memory instead
	// of going through a plaintext temp file + shred pass on every request.
	data, err := os.ReadFile(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return echo.NewHTTPError(http.StatusNotFound, "thumbnail not found")
		}
		return echo.NewHTTPError(http.StatusInternalServerError, "read thumbnail failed")
	}

	// Legacy plaintext thumbs written before envelope encryption serve as-is;
	// migrate-encrypt converts the rest.
	plain := data
	if IsEncrypted(data) {
		var buf bytes.Buffer
		if err := s.masterKey.DecryptFromFile(&buf, bytes.NewReader(data)); err != nil {
			return echo.NewHTTPError(http.StatusInternalServerError, "decrypt failed")
		}
		plain = buf.Bytes()
	}
	setMediaHeaders(c, "image/jpeg", "private, max-age=31536000, immutable")
	return c.Blob(http.StatusOK, "image/jpeg", plain)
}

// LoadThumbnailForMedia returns the decrypted JPEG thumbnail bytes for a
// stored media file path. Used by face-crop serving so avatars come from the
// already-small plaintext thumbnail instead of decrypting the original.
func (s *Storage) LoadThumbnailForMedia(userID, filePath string) ([]byte, error) {
	base := filepath.Base(filePath)
	ext := filepath.Ext(base)
	hash := strings.TrimSuffix(base, ext)
	if hash == "" || hash == "." || hash == ".." || strings.ContainsAny(hash, `/\`) {
		return nil, fmt.Errorf("invalid media filename")
	}
	thumbDir, err := filepath.Abs(s.thumbDir(userID))
	if err != nil {
		return nil, fmt.Errorf("resolve thumb dir: %w", err)
	}
	absPath, err := filepath.Abs(filepath.Join(thumbDir, hash+".jpg"))
	if err != nil {
		return nil, fmt.Errorf("resolve thumb path: %w", err)
	}
	if !containedIn(absPath, thumbDir) {
		return nil, fmt.Errorf("invalid thumbnail path")
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	if !IsEncrypted(data) {
		return data, nil
	}
	var buf bytes.Buffer
	if err := s.masterKey.DecryptFromFile(&buf, bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("decrypt thumbnail: %w", err)
	}
	return buf.Bytes(), nil
}

// setMediaHeaders pins the sniffed type and stops the browser treating the
// bytes as an active document. Unknown types download instead of rendering.
func setMediaHeaders(c echo.Context, contentType, cacheControl string) {
	disp := "inline"
	if contentType == "application/octet-stream" {
		disp = "attachment"
	}
	h := c.Response().Header()
	h.Set("Content-Type", contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Disposition", disp)
	h.Set("Cache-Control", cacheControl)
}
