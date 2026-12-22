package media

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestShredAndRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain.tmp")
	if err := os.WriteFile(path, []byte("sensitive plaintext"), 0600); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	ShredAndRemove(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected temp removed, stat err = %v", err)
	}
	// Removing a missing/empty path is a safe no-op.
	ShredAndRemove(path)
	ShredAndRemove("")
}

func TestValidateUpload_AllowedExtension(t *testing.T) {
	s := newTestStorage(t.TempDir())
	// Minimal JPEG bytes: SOI + APP0 marker
	jpegData := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 0}
	if err := s.ValidateUpload(jpegData, ".jpg"); err != nil {
		t.Fatalf("expected valid .jpg, got: %v", err)
	}
}

func TestValidateUpload_DisallowedExtension(t *testing.T) {
	s := newTestStorage(t.TempDir())
	data := []byte("some content")
	if err := s.ValidateUpload(data, ".exe"); err == nil {
		t.Fatal("expected error for .exe extension")
	}
}

func TestValidateUpload_WrongMagicBytes(t *testing.T) {
	s := newTestStorage(t.TempDir())
	// PNG extension but JPEG magic bytes
	data := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	if err := s.ValidateUpload(data, ".png"); err == nil {
		t.Fatal("expected error for mismatched magic bytes")
	}
}

func TestValidateUpload_TooSmall(t *testing.T) {
	s := newTestStorage(t.TempDir())
	// Only 2 bytes, need at least 3 for JPEG magic
	data := []byte{0xFF, 0xD8}
	if err := s.ValidateUpload(data, ".jpg"); err == nil {
		t.Fatal("expected error for too-small file")
	}
}

func TestValidateUpload_HEIC_ContentChecked(t *testing.T) {
	s := newTestStorage(t.TempDir())

	// valid HEIF container: ftyp box + "heic" brand
	valid := make([]byte, 16)
	binary.BigEndian.PutUint32(valid[0:4], 16)
	copy(valid[4:8], "ftyp")
	copy(valid[8:12], "heic")
	for _, ext := range []string{".heic", ".heif"} {
		if err := s.ValidateUpload(valid, ext); err != nil {
			t.Fatalf("expected valid %s, got: %v", ext, err)
		}
	}

	// fake .heic: JPEG magic bytes with a heic extension
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 0}
	if err := s.ValidateUpload(jpeg, ".heic"); err == nil {
		t.Fatal("expected error for JPEG content with .heic extension")
	}

	// ftyp present but non-HEIF brand
	other := make([]byte, 12)
	binary.BigEndian.PutUint32(other[0:4], 12)
	copy(other[4:8], "ftyp")
	copy(other[8:12], "qt  ")
	if err := s.ValidateUpload(other, ".heic"); err == nil {
		t.Fatal("expected error for non-HEIF ftyp brand")
	}

	// AVIF brand accepted under .heif
	avif := make([]byte, 12)
	binary.BigEndian.PutUint32(avif[0:4], 12)
	copy(avif[4:8], "ftyp")
	copy(avif[8:12], "avif")
	if err := s.ValidateUpload(avif, ".heif"); err != nil {
		t.Fatalf("expected valid .heif with avif brand, got: %v", err)
	}
}

func TestValidateUpload_WebP(t *testing.T) {
	s := newTestStorage(t.TempDir())
	// Minimal WebP: RIFF header + WEBP at offset 8
	data := []byte{
		0x52, 0x49, 0x46, 0x46, // RIFF
		0x00, 0x00, 0x00, 0x00, // file size placeholder
		0x57, 0x45, 0x42, 0x50, // WEBP
	}
	if err := s.ValidateUpload(data, ".webp"); err != nil {
		t.Fatalf("expected valid .webp, got: %v", err)
	}
}

func TestValidateUpload_WebP_Invalid(t *testing.T) {
	s := newTestStorage(t.TempDir())
	// RIFF header but not WEBP at offset 8
	data := []byte{
		0x52, 0x49, 0x46, 0x46, // RIFF
		0x00, 0x00, 0x00, 0x00,
		0x57, 0x45, 0x42, 0x4E, // "WEBN" not "WEBP"
	}
	if err := s.ValidateUpload(data, ".webp"); err == nil {
		t.Fatal("expected error for invalid WebP")
	}
}

func TestValidateUpload_MP4(t *testing.T) {
	s := newTestStorage(t.TempDir())
	// MP4s from real devices have varying ftyp box sizes — all valid.
	sizes := []uint32{0x14, 0x18, 0x1C, 0x20, 0x24}
	for _, size := range sizes {
		data := make([]byte, 8)
		binary.BigEndian.PutUint32(data[0:4], size)
		copy(data[4:8], "ftyp")
		if err := s.ValidateUpload(data, ".mp4"); err != nil {
			t.Fatalf("expected valid .mp4 with ftyp size 0x%X, got: %v", size, err)
		}
	}
}

func TestValidateUpload_MP4_Invalid(t *testing.T) {
	s := newTestStorage(t.TempDir())
	// Correct box size but wrong type
	data := []byte{
		0x00, 0x00, 0x00, 0x18,
		0x66, 0x74, 0x79, 0x71, // "ftyq" not "ftyp"
	}
	if err := s.ValidateUpload(data, ".mp4"); err == nil {
		t.Fatal("expected error for invalid MP4")
	}
}

func TestValidateUpload_MP4_ImplausibleBoxSize(t *testing.T) {
	s := newTestStorage(t.TempDir())
	for _, size := range []uint32{0, 4, 7, 65, 0xFFFFFFFF} {
		data := make([]byte, 8)
		binary.BigEndian.PutUint32(data[0:4], size)
		copy(data[4:8], "ftyp")
		if err := s.ValidateUpload(data, ".mp4"); err == nil {
			t.Fatalf("expected error for implausible ftyp box size %d", size)
		}
	}
}

func TestValidateUpload_MOV_VaryingBoxSize(t *testing.T) {
	s := newTestStorage(t.TempDir())
	// iPhone MOV files commonly use 0x14 or 0x18; other cameras differ.
	sizes := []uint32{0x14, 0x18, 0x1C, 0x20}
	for _, size := range sizes {
		data := make([]byte, 8)
		binary.BigEndian.PutUint32(data[0:4], size)
		copy(data[4:8], "ftyp")
		if err := s.ValidateUpload(data, ".mov"); err != nil {
			t.Fatalf("expected valid .mov with ftyp size 0x%X, got: %v", size, err)
		}
	}
}

func TestValidateUpload_MOV_Invalid(t *testing.T) {
	s := newTestStorage(t.TempDir())
	// plausible size but not an ftyp box
	data := []byte{0x00, 0x00, 0x00, 0x14, 'f', 'r', 'e', 'e'}
	if err := s.ValidateUpload(data, ".mov"); err == nil {
		t.Fatal("expected error for invalid MOV")
	}
}

func newEchoContext() (echo.Context, *httptest.ResponseRecorder) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	return e.NewContext(req, rec), rec
}

func TestServeFile_UnknownTypeDownloads(t *testing.T) {
	s := newTestStorage(t.TempDir())
	plain := []byte("not a picture")
	if _, _, _, err := s.SaveFileFromReader("testuser", bytes.NewReader(plain), "note.bin"); err != nil {
		t.Fatalf("save: %v", err)
	}
	c, rec := newEchoContext()
	if err := s.ServeFile(c, "testuser", "note.bin"); err != nil {
		t.Fatalf("serve: %v", err)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != "attachment" {
		t.Fatalf("Content-Disposition = %q, want attachment", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestServeThumbnail_PathTraversal(t *testing.T) {
	s := newTestStorage(t.TempDir())
	c, _ := newEchoContext()

	err := s.ServeThumbnail(c, "testuser", "../../../etc/passwd.jpg")
	if err == nil {
		t.Fatal("expected error for path traversal in thumbnail")
	}
	he, ok := err.(*echo.HTTPError)
	if !ok || he.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden, got: %v", err)
	}
}

func TestServeThumbnail_AbsolutePath(t *testing.T) {
	s := newTestStorage(t.TempDir())
	c, _ := newEchoContext()

	err := s.ServeThumbnail(c, "testuser", "/etc/passwd.jpg")
	if err == nil {
		t.Fatal("expected error for absolute path in thumbnail")
	}
	he, ok := err.(*echo.HTTPError)
	if !ok || he.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden, got: %v", err)
	}
}

func TestServeThumbnail_NotFound(t *testing.T) {
	s := newTestStorage(t.TempDir())
	c, _ := newEchoContext()

	err := s.ServeThumbnail(c, "testuser", "nonexistent.jpg")
	if err == nil {
		t.Fatal("expected error for missing thumbnail")
	}
	he, ok := err.(*echo.HTTPError)
	if !ok || he.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got: %v", err)
	}
}

func TestServeThumbnail_Valid(t *testing.T) {
	tmpDir := t.TempDir()
	s := newTestStorage(tmpDir)
	c, rec := newEchoContext()

	userID := "testuser"
	thumbDir := s.thumbDir(userID)
	os.MkdirAll(thumbDir, 0755)
	plain := []byte("fake jpg data")
	if err := encryptFile(s.masterKey, writeTemp(t, plain), filepath.Join(thumbDir, "abc123.jpg")); err != nil {
		t.Fatalf("encrypt thumb: %v", err)
	}

	err := s.ServeThumbnail(c, userID, "abc123.png")
	if err != nil {
		t.Fatalf("expected valid thumbnail serve, got: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
	if !bytes.Equal(rec.Body.Bytes(), plain) {
		t.Fatal("served thumbnail differs from plaintext")
	}
}

func TestServeThumbnail_LegacyPlaintext(t *testing.T) {
	s := newTestStorage(t.TempDir())
	userID := "testuser"
	thumbDir := s.thumbDir(userID)
	if err := os.MkdirAll(thumbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	plain := []byte("legacy jpg")
	if err := os.WriteFile(filepath.Join(thumbDir, "old.jpg"), plain, 0o644); err != nil {
		t.Fatal(err)
	}
	c, rec := newEchoContext()
	if err := s.ServeThumbnail(c, userID, "old.jpg"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rec.Body.Bytes(), plain) {
		t.Fatal("legacy plaintext thumbnail not served")
	}
}

// 1x1 lossless WebP (RIFF/WEBP, VP8L chunk). Used to prove the webp decoder is
// registered — without the blank import image.Decode fails with
// "unknown format" and every WebP upload permanently loses its thumbnail.
const tinyWebP = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="

func TestGenerateThumbnail_WebP(t *testing.T) {
	s := newTestStorage(t.TempDir())
	data, err := base64.StdEncoding.DecodeString(tinyWebP)
	if err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	if _, format, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || format != "webp" {
		t.Fatalf("webp decoder not registered: format=%q err=%v", format, err)
	}

	if _, mediaPath, _, err := s.SaveFileFromReader("u1", bytes.NewReader(data), "pic.webp"); err != nil {
		t.Fatalf("save: %v", err)
	} else if err := s.GenerateThumbnailForFile("u1", mediaPath); err != nil {
		t.Fatalf("generate webp thumbnail: %v", err)
	}

	thumbDir := s.thumbDir("u1")
	entries, err := os.ReadDir(thumbDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one thumbnail on disk, got %d (err=%v)", len(entries), err)
	}
}

// HEIC/HEIF have no Go decoder; they must reach ffmpeg instead of failing the
// extension dispatch outright. The command itself may fail (no ffmpeg, or
// garbage input), but never with "unsupported thumbnail ext".
func TestGenerateThumbnail_HEIFRoutesToFFmpeg(t *testing.T) {
	s := newTestStorage(t.TempDir())
	for _, ext := range []string{".heic", ".heif"} {
		if _, mediaPath, _, err := s.SaveFileFromReader("u1", strings.NewReader("not really heif"), "pic"+ext); err != nil {
			t.Fatalf("save %s: %v", ext, err)
		} else if err := s.GenerateThumbnailForFile("u1", mediaPath); err != nil {
			if strings.Contains(err.Error(), "unsupported thumbnail ext") {
				t.Fatalf("%s hit the unsupported-ext branch: %v", ext, err)
			}
		}
	}
}

func writeTemp(t *testing.T, data []byte) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "plain-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return f.Name()
}

func TestResolveUserMediaPath_SymlinkEscape(t *testing.T) {
	tmpDir := t.TempDir()
	s := newTestStorage(tmpDir)
	userID := "testuser"
	mediaDir := s.mediaDir(userID)
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}

	secret := filepath.Join(tmpDir, "..", fmt.Sprintf("prism-secret-%d", os.Getpid()))
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(secret) })

	link := filepath.Join(mediaDir, "link.txt")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	if _, err := s.ResolveUserMediaPath(userID, "link.txt"); err == nil {
		t.Fatal("expected error for symlink escaping the media dir")
	}
}

func TestResolveUserMediaPath_Valid(t *testing.T) {
	s := newTestStorage(t.TempDir())
	resolved, err := s.ResolveUserMediaPath("testuser", "photo.jpg")
	if err != nil {
		t.Fatalf("expected valid path, got: %v", err)
	}
	mediaDir := s.mediaDir("testuser")
	absMediaDir, _ := filepath.Abs(mediaDir)
	if !containedIn(resolved, absMediaDir) {
		t.Fatalf("resolved path %s should be under %s", resolved, absMediaDir)
	}
}

func TestResolveUserMediaPath_Traversal(t *testing.T) {
	s := newTestStorage(t.TempDir())
	_, err := s.ResolveUserMediaPath("testuser", "../../../etc/passwd")
	if err == nil {
		t.Fatal("expected error for path traversal")
	}
}

func TestResolveUserMediaPath_AbsoluteOutside(t *testing.T) {
	s := newTestStorage(t.TempDir())
	_, err := s.ResolveUserMediaPath("testuser", "/etc/passwd")
	if err == nil {
		t.Fatal("expected error for absolute path outside media dir")
	}
}

func TestMediaDir_TraversalUserID(t *testing.T) {
	s := newTestStorage("/safe/base")
	dir := s.mediaDir("../../../etc")
	absDir, _ := filepath.Abs(dir)
	safeBase, _ := filepath.Abs("/safe/base")
	// Should not escape the base path
	if !containedIn(absDir, safeBase) {
		t.Fatalf("mediaDir escaped base path: %s is not under %s", absDir, safeBase)
	}
}

func TestContainedIn(t *testing.T) {
	cases := []struct {
		name   string
		target string
		dir    string
		want   bool
	}{
		{"direct child", "/storage/users/alice/media/photo.jpg", "/storage/users/alice", true},
		{"equals dir", "/storage/users/alice", "/storage/users/alice", true},
		{"nested child", "/storage/users/alice/media/thumb/1.jpg", "/storage/users/alice/media", true},
		{"prefix sibling", "/storage/users-evil/photo.jpg", "/storage/users", false},
		{"overlapping name", "/storage/usersevil", "/storage/users", false},
		{"outside tree", "/etc/passwd", "/storage/users", false},
		{"traversal", "../../etc/passwd", "/storage/users", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containedIn(tc.target, tc.dir); got != tc.want {
				t.Fatalf("containedIn(%q, %q) = %v, want %v", tc.target, tc.dir, got, tc.want)
			}
		})
	}
}

func TestServeFile_SymlinkEscape(t *testing.T) {
	tmpDir := t.TempDir()
	s := newTestStorage(tmpDir)
	c, _ := newEchoContext()

	userID := "testuser"
	mediaDir := s.mediaDir(userID)
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}

	secret := filepath.Join(tmpDir, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(mediaDir, "evil.jpg")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	err := s.ServeFile(c, userID, "evil.jpg")
	if err == nil {
		t.Fatal("expected error for symlink escaping the media dir")
	}
	he, ok := err.(*echo.HTTPError)
	if !ok || he.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden, got: %v", err)
	}
}

func TestServeFile_SymlinkInsideMediaDir(t *testing.T) {
	tmpDir := t.TempDir()
	s := newTestStorage(tmpDir)
	c, rec := newEchoContext()

	userID := "testuser"
	mediaDir := s.mediaDir(userID)
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}

	real := filepath.Join(mediaDir, "real.jpg")
	// Media files are encrypted on disk, so write a valid encrypted JPEG-like
	// payload rather than a raw plaintext one.
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 'x', 'y', 'z'}
	var enc bytes.Buffer
	if err := s.masterKey.EncryptToFile(&enc, bytes.NewReader(jpeg)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, enc.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(mediaDir, "alias.jpg")
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	err := s.ServeFile(c, userID, "alias.jpg")
	if err != nil {
		t.Fatalf("expected symlink inside media dir to serve, got: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
	if !bytes.Equal(rec.Body.Bytes(), jpeg) {
		t.Fatal("served bytes differ from stored plaintext")
	}
}

func TestThumbDir_TraversalUserID(t *testing.T) {
	s := newTestStorage("/safe/base")
	dir := s.thumbDir("../../../etc")
	absDir, _ := filepath.Abs(dir)
	safeBase, _ := filepath.Abs("/safe/base")
	if !containedIn(absDir, safeBase) {
		t.Fatalf("thumbDir escaped base path: %s is not under %s", absDir, safeBase)
	}
}

func newEchoContextWithRange(rangeHeader string) (echo.Context, *httptest.ResponseRecorder) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Range", rangeHeader)
	rec := httptest.NewRecorder()
	return e.NewContext(req, rec), rec
}

func TestServeFile_VideoRangeOnlyDecryptsRequestedChunks(t *testing.T) {
	s := newTestStorage(t.TempDir())
	userID := "testuser"
	size := 2*chunkSize + 1000
	plain := make([]byte, size)
	for i := range plain {
		plain[i] = byte(i * 7)
	}
	_, mediaPath, _, err := s.SaveFileFromReader(userID, bytes.NewReader(plain), "clip.mp4")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	// Corrupt chunk 1 (0-based). A 206 for a chunk-0 range must still succeed,
	// proving the server decrypts only the chunks overlapping the range.
	raw, err := os.ReadFile(mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	raw[headerSize+chunkRecordSize+4+nonceSize] ^= 0xFF
	if err := os.WriteFile(mediaPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	c, rec := newEchoContextWithRange("bytes=1000-1999")
	if err := s.ServeFile(c, userID, "clip.mp4"); err != nil {
		t.Fatalf("serve range: %v", err)
	}
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", rec.Code)
	}
	if got := rec.Header().Get("Content-Range"); got != fmt.Sprintf("bytes 1000-1999/%d", size) {
		t.Fatalf("Content-Range = %q", got)
	}
	if got := rec.Header().Get("Accept-Ranges"); got != "bytes" {
		t.Fatalf("Accept-Ranges = %q", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), plain[1000:2000]) {
		t.Fatal("range body differs from stored plaintext")
	}
}

func TestServeFile_VideoRangeClampSuffixAndInvalid(t *testing.T) {
	s := newTestStorage(t.TempDir())
	userID := "testuser"
	size := chunkSize + 500
	plain := make([]byte, size)
	for i := range plain {
		plain[i] = byte(i * 13)
	}
	if _, _, _, err := s.SaveFileFromReader(userID, bytes.NewReader(plain), "clip.mp4"); err != nil {
		t.Fatalf("save: %v", err)
	}

	// End past EOF clamps to the last byte.
	c, rec := newEchoContextWithRange(fmt.Sprintf("bytes=100-%d", size+9999))
	if err := s.ServeFile(c, userID, "clip.mp4"); err != nil {
		t.Fatalf("serve clamp: %v", err)
	}
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("clamp status = %d, want 206", rec.Code)
	}
	if got, want := rec.Header().Get("Content-Range"), fmt.Sprintf("bytes 100-%d/%d", size-1, size); got != want {
		t.Fatalf("clamp Content-Range = %q, want %q", got, want)
	}
	if !bytes.Equal(rec.Body.Bytes(), plain[100:]) {
		t.Fatal("clamped body differs from plaintext")
	}

	// Suffix range: last 500 bytes.
	c, rec = newEchoContextWithRange("bytes=-500")
	if err := s.ServeFile(c, userID, "clip.mp4"); err != nil {
		t.Fatalf("serve suffix: %v", err)
	}
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("suffix status = %d, want 206", rec.Code)
	}
	if !bytes.Equal(rec.Body.Bytes(), plain[size-500:]) {
		t.Fatal("suffix body differs from plaintext")
	}

	// Invalid ranges return 416.
	for _, h := range []string{"bytes=abc", fmt.Sprintf("bytes=%d-", size), "bytes=10-5"} {
		c, _ = newEchoContextWithRange(h)
		err := s.ServeFile(c, userID, "clip.mp4")
		if err == nil {
			t.Fatalf("range %q: expected error", h)
		}
		he, ok := err.(*echo.HTTPError)
		if !ok || he.Code != http.StatusRequestedRangeNotSatisfiable {
			t.Fatalf("range %q: expected 416, got %v", h, err)
		}
	}
}

func newTestStorage(dir string) *Storage {
	return NewStorage(dir, testMasterKey())
}

func TestStorage_EncryptAndServeRoundTrip(t *testing.T) {
	s := newTestStorage(t.TempDir())
	userID := "testuser"

	plain := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xDE, 0xAD, 0xBE, 0xEF}
	filename, mediaPath, _, err := s.SaveFileFromReader(userID, bytes.NewReader(plain), "abc.jpg")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if filename != "abc.jpg" {
		t.Fatalf("filename = %s, want abc.jpg", filename)
	}

	// On-disk file must be the encrypted envelope, not the plaintext.
	onDisk, err := os.ReadFile(mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	if !IsEncrypted(onDisk) {
		t.Fatal("stored media file is not encrypted (missing PRE1 header)")
	}

	// ServeFile decrypts and returns the original bytes.
	c, rec := newEchoContext()
	if err := s.ServeFile(c, userID, "abc.jpg"); err != nil {
		t.Fatalf("serve: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("serve status = %d, want 200", rec.Code)
	}
	if !bytes.Equal(rec.Body.Bytes(), plain) {
		t.Fatal("served bytes differ from original plaintext")
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != "inline" {
		t.Fatalf("Content-Disposition = %q, want inline", got)
	}

	// OpenDecryptedTemp returns a seekable temp copy that vanishes on Close.
	decrypted, err := s.OpenDecryptedTemp(mediaPath)
	if err != nil {
		t.Fatalf("open decrypted temp: %v", err)
	}
	tmpName := decrypted.Name()
	got, err := io.ReadAll(decrypted)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatal("decrypted temp bytes differ from original")
	}
	if err := decrypted.Close(); err != nil {
		t.Fatalf("close decrypted temp: %v", err)
	}
	if _, err := os.Stat(tmpName); !os.IsNotExist(err) {
		t.Fatal("plaintext temp file survived Close()")
	}
}

// sanitizePath must be safe on its own — the fallback path in mediaDir() is
// not re-validated by containedIn. It may only strip to an innocuous single
// component, never a traversal that filepath.Join would lift up a level.
func TestSanitizePath_TraversalInputs(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"user-1", "user-1"},
		{"..", ""},
		{"../", ""},
		{"../../etc", "....etc"},
		{"../../etc/passwd", "....etcpasswd"},
		{"a/../../b", "a....b"},
		{"/etc", "etc"},
		{`..\..\evil`, `....evil`}, // backslash is not a separator on the serving host
		{"/abs/path", "abspath"},
	}
	for _, tc := range cases {
		got := sanitizePath(tc.in)
		if got != tc.want {
			t.Errorf("sanitizePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
		// invariant: the sanitized value joins in as a single innocent
		// component — up to base's parent is an escape.
		base := "/storage/base"
		j := filepath.Join(base, got)
		rel, err := filepath.Rel(base, j)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Errorf("sanitizePath(%q) escapes base: %q", tc.in, got)
		}
	}
}
