package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	_ "golang.org/x/image/webp"
	_ "image/gif"
	_ "image/png"

	"golang.org/x/image/draw"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

type Storage struct {
	basePath  string
	masterKey *MasterKey
}

func NewStorage(basePath string, masterKey *MasterKey) *Storage {
	return &Storage{basePath: basePath, masterKey: masterKey}
}

func (s *Storage) MediaDir(userID string) string {
	return s.mediaDir(userID)
}

func (s *Storage) ThumbDir(userID string) string {
	return s.thumbDir(userID)
}

// containedIn reports whether target lies inside dir (or equals it). Never
// use bare strings.HasPrefix for this: with dir="/storage/users",
// "/storage/users-evil" shares the prefix but is clearly outside.
func containedIn(target, dir string) bool {
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		return false
	}
	return rel == "." || (!filepath.IsAbs(rel) && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func (s *Storage) mediaDir(userID string) string {
	base := filepath.Join(s.basePath, userID)
	clean := filepath.Clean(base)
	if !containedIn(clean, filepath.Clean(s.basePath)) {
		return filepath.Join(s.basePath, sanitizePath(userID), "media")
	}
	return filepath.Join(clean, "media")
}

func (s *Storage) thumbDir(userID string) string {
	base := filepath.Join(s.basePath, userID)
	clean := filepath.Clean(base)
	if !containedIn(clean, filepath.Clean(s.basePath)) {
		return filepath.Join(s.basePath, sanitizePath(userID), "media", "thumbnails")
	}
	return filepath.Join(clean, "media", "thumbnails")
}

// sanitizePath is a defense-in-depth allowlist for a path component derived
// from an untrusted identifier (userID). Only [A-Za-z0-9._-] survive, so
// separators and traversal are dropped; a bare ".." (which filepath.Join
// would lift to the parent) is rejected. The primary security boundary is
// containedIn() + symlink resolution — this must not be relied on alone.
func sanitizePath(p string) string {
	var b strings.Builder
	for _, r := range p {
		if (r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if s == ".." {
		return ""
	}
	return s
}

func (s *Storage) SaveFileFromBytes(userID string, data []byte, filename string) (string, string, string, error) {
	return s.SaveFileFromReader(userID, bytes.NewReader(data), filename)
}

// SaveFileFromReader streams src to disk without loading the whole file into
// memory. Returns (filename, mediaPath, thumbPath, error).
func (s *Storage) SaveFileFromReader(userID string, src io.Reader, filename string) (string, string, string, error) {
	mediaDir := s.mediaDir(userID)
	if err := os.MkdirAll(mediaDir, 0755); err != nil {
		return "", "", "", fmt.Errorf("create media dir: %w", err)
	}

	tmpPath := filepath.Join(mediaDir, "."+uuid.New().String()+".tmp")
	f, err := os.Create(tmpPath)
	if err != nil {
		return "", "", "", fmt.Errorf("create tmp file: %w", err)
	}
	if err := s.masterKey.EncryptToFile(f, src); err != nil {
		f.Close()
		os.Remove(tmpPath)
		return "", "", "", fmt.Errorf("encrypt file: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpPath)
		return "", "", "", fmt.Errorf("close file: %w", err)
	}

	mediaPath := filepath.Join(mediaDir, filename)
	if err := ReplaceFile(tmpPath, mediaPath); err != nil {
		os.Remove(tmpPath)
		return "", "", "", fmt.Errorf("rename file: %w", err)
	}

	// Thumbnails are generated async by the upload handler (off the request
	// path) — see Handler.processImageMetadataAsync.
	return filename, mediaPath, "", nil
}

// SaveProfileImage stores a profile/cover picture under the user's
// .profile/ directory (outside the media library). ext must already be
// validated via ValidateUpload. Returns the media-relative path (e.g.
// ".profile/profile_ab12cd.jpg") suitable for users.image/cover_image.
func (s *Storage) SaveProfileImage(userID string, data []byte, ext string) (string, error) {
	mediaDir := s.mediaDir(userID)
	profileDir := filepath.Join(mediaDir, ".profile")
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		return "", fmt.Errorf("create profile dir: %w", err)
	}
	filename := "profile_" + uuid.New().String()[:8] + ext
	relPath := filepath.Join(".profile", filename)

	// Path-traversal guard: same invariant as ServeFile (absPath under mediaDir).
	absPath, err := filepath.Abs(filepath.Join(mediaDir, relPath))
	if err != nil {
		return "", fmt.Errorf("resolve profile path: %w", err)
	}
	absDir, err := filepath.Abs(mediaDir)
	if err != nil || !containedIn(absPath, absDir) {
		return "", fmt.Errorf("invalid profile path")
	}
	f, err := os.Create(absPath)
	if err != nil {
		return "", fmt.Errorf("create profile image: %w", err)
	}
	defer f.Close()
	if err := s.masterKey.EncryptToFile(f, bytes.NewReader(data)); err != nil {
		os.Remove(absPath)
		return "", fmt.Errorf("encrypt profile image: %w", err)
	}
	return relPath, nil
}

// OpenDecryptedTemp decrypts the media file at absPath into a new temp file
// and returns it opened for reading. Caller MUST call Close() (which also
// removes the temp file — see decryptedTempFile.Close below). Used by every
// consumer that needs a real seekable file on disk: EXIF parsing, thumbnail
// generation, ffmpeg/ffprobe, and file serving.
func (s *Storage) OpenDecryptedTemp(absPath string) (*decryptedTempFile, error) {
	src, err := os.Open(absPath)
	if err != nil {
		return nil, fmt.Errorf("open source: %w", err)
	}

	tmp, err := os.CreateTemp("", "prism-dec-*")
	if err != nil {
		src.Close()
		return nil, fmt.Errorf("create temp file: %w", err)
	}
	// 0600: only the prism process user can read this plaintext temp copy.
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		src.Close()
		return nil, fmt.Errorf("chmod temp file: %w", err)
	}

	if err := s.masterKey.DecryptFromFile(tmp, src); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		src.Close()
		return nil, fmt.Errorf("decrypt: %w", err)
	}
	// The encrypted source is no longer needed. Leaving it open leaks a
	// descriptor per call and keeps the media file locked on Windows.
	src.Close()
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		src.Close()
		return nil, err
	}
	return &decryptedTempFile{File: tmp}, nil
}

// decryptedTempFile wraps *os.File so Close() also shreds and removes the
// plaintext temp copy. The temp copy must never outlive the request/job that
// created it.
type decryptedTempFile struct {
	*os.File
}

func (d *decryptedTempFile) Close() error {
	err := d.File.Close()
	ShredAndRemove(d.File.Name())
	return err
}

// ShredAndRemove overwrites path with zeros before unlinking it. Best-effort:
// failures are ignored because callers use this on cleanup paths. A partial
// or failed overwrite still proceeds to os.Remove so no plaintext temp file is
// left behind.
func ShredAndRemove(path string) {
	if path == "" {
		return
	}
	if fi, statErr := os.Stat(path); statErr == nil && fi.Size() > 0 {
		if f, openErr := os.OpenFile(path, os.O_WRONLY, 0600); openErr == nil {
			zeros := make([]byte, 64*1024)
			written := int64(0)
			for written < fi.Size() {
				n := int64(len(zeros))
				if fi.Size()-written < n {
					n = fi.Size() - written
				}
				w, writeErr := f.Write(zeros[:n])
				written += int64(w)
				if writeErr != nil || w == 0 {
					break
				}
			}
			f.Close()
		}
	}
	os.Remove(path)
}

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

	const maxWidth = 300
	bounds := src.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()

	newW := w
	newH := h
	if w > maxWidth {
		newW = maxWidth
		newH = h * maxWidth / w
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

func (s *Storage) DeleteFile(userID, filename string) error {
	mediaPath := filepath.Join(s.mediaDir(userID), filename)
	if err := os.Remove(mediaPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete media: %w", err)
	}

	ext := filepath.Ext(filename)
	hash := strings.TrimSuffix(filename, ext)
	thumbPath := filepath.Join(s.thumbDir(userID), hash+".jpg")
	os.Remove(thumbPath)

	return nil
}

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

	ext := strings.ToLower(filepath.Ext(absPath))
	contentType := mimeTypes[ext]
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
	size := stream.Size()
	rangeHeader := c.Request().Header.Get("Range")
	parts := strings.SplitN(strings.TrimPrefix(rangeHeader, "bytes="), "-", 2)
	if len(parts) != 2 {
		return echo.NewHTTPError(416, "invalid range")
	}

	var start, end int64
	if parts[0] == "" {
		// Suffix range: "bytes=-N" selects the final N bytes.
		n, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || n <= 0 || size == 0 {
			return echo.NewHTTPError(416, "invalid range")
		}
		if n > size {
			n = size
		}
		start, end = size-n, size-1
	} else {
		var err error
		start, err = strconv.ParseInt(parts[0], 10, 64)
		if err != nil || start < 0 || start >= size {
			return echo.NewHTTPError(416, "invalid range")
		}
		end = size - 1
		if parts[1] != "" {
			end, err = strconv.ParseInt(parts[1], 10, 64)
			if err != nil || end < start {
				return echo.NewHTTPError(416, "invalid range")
			}
			if end >= size {
				end = size - 1
			}
		}
	}

	length := end - start + 1
	c.Response().Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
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

	absPath := filepath.Join(thumbDir, cleanName)
	absPath, err = filepath.Abs(absPath)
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

// ResolveUserMediaPath joins filePath against the caller's media dir and
// rejects any path that escapes it. Returns an absolute, validated path.
func (s *Storage) ResolveUserMediaPath(userID, filePath string) (string, error) {
	mediaDir, err := filepath.Abs(s.mediaDir(userID))
	if err != nil {
		return "", fmt.Errorf("resolve media dir: %w", err)
	}

	cleanInput := filepath.Clean(filePath)
	// If the caller passes an absolute path, make it relative to mediaDir so
	// a path inside mediaDir still resolves, but an outside path is rejected.
	if filepath.IsAbs(cleanInput) {
		rel, err := filepath.Rel(mediaDir, cleanInput)
		if err != nil || escapesDir(rel) {
			return "", fmt.Errorf("forbidden: path outside media dir")
		}
		cleanInput = rel
	} else if strings.HasPrefix(cleanInput, "/") || strings.HasPrefix(cleanInput, `\`) || filepath.VolumeName(cleanInput) != "" {
		// Windows treats "/etc/passwd" as root-relative rather than absolute,
		// so filepath.IsAbs misses it. Reject rooted/drive-qualified paths
		// that did not resolve via the absolute-path branch above.
		return "", fmt.Errorf("forbidden: path outside media dir")
	}

	absPath, err := filepath.Abs(filepath.Join(mediaDir, cleanInput))
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}
	// Resolve symlinks on both sides before the containment check — same
	// rationale as ServeFile. A not-yet-existing target is not a security
	// failure (callers resolve paths before creating files).
	if resolvedPath, perr := filepath.EvalSymlinks(absPath); perr == nil {
		if resolvedDir, derr := filepath.EvalSymlinks(mediaDir); derr == nil {
			absPath, mediaDir = resolvedPath, resolvedDir
		}
	}
	if !containedIn(absPath, mediaDir) {
		return "", fmt.Errorf("forbidden: path outside media dir")
	}
	return absPath, nil
}

// escapesDir reports whether a filepath.Rel result climbs out of dir.
func escapesDir(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel)
}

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
