package media

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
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

// DeleteFile removes a stored media file and its derived thumbnail.
func (s *Storage) DeleteFile(userID, filename string) error {
	mediaPath := filepath.Join(s.mediaDir(userID), filename)
	if err := os.Remove(mediaPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete media: %w", err)
	}

	ext := filepath.Ext(filename)
	hash := strings.TrimSuffix(filename, ext)
	os.Remove(filepath.Join(s.thumbDir(userID), hash+".jpg"))
	return nil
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
