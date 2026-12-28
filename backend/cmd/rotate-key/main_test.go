package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	mw "github.com/ltless/prism/internal/media"
)

func testKey(t *testing.T, b byte) *mw.MasterKey {
	t.Helper()
	mk, err := mw.LoadMasterKey(bytes.Repeat([]byte{b}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return mk
}

func TestRotate_RewrapsEncryptedAndSkipsPlaintext(t *testing.T) {
	root := t.TempDir()
	oldKey := testKey(t, 0x11)
	newKey := testKey(t, 0x22)

	plaintext := bytes.Repeat([]byte("photo-bytes"), 5000)
	var enc bytes.Buffer
	if err := oldKey.EncryptToFile(&enc, bytes.NewReader(plaintext)); err != nil {
		t.Fatal(err)
	}
	encryptedPath := filepath.Join(root, "user1", "media", "a.jpg")
	if err := os.MkdirAll(filepath.Dir(encryptedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(encryptedPath, enc.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	alreadyPath := filepath.Join(root, "user1", "media", "b.jpg")
	var encNew bytes.Buffer
	if err := newKey.EncryptToFile(&encNew, bytes.NewReader([]byte("new key file"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(alreadyPath, encNew.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	plainPath := filepath.Join(root, "user1", "media", "legacy.jpg")
	if err := os.WriteFile(plainPath, []byte{0xFF, 0xD8, 0xFF, 0xE0}, 0o644); err != nil {
		t.Fatal(err)
	}

	stats := rotate(root, oldKey, newKey)
	if stats.Files != 3 || stats.Rotated != 1 || stats.AlreadyRotated != 1 || stats.Plaintext != 1 || stats.Failed != 0 {
		t.Fatalf("stats = %+v", stats)
	}

	rotated, err := os.ReadFile(encryptedPath)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := newKey.DecryptFromFile(&out, bytes.NewReader(rotated)); err != nil {
		t.Fatalf("decrypt with new key: %v", err)
	}
	if !bytes.Equal(out.Bytes(), plaintext) {
		t.Fatal("rotated file plaintext mismatch")
	}
	if err := oldKey.VerifyReader(bytes.NewReader(rotated)); err == nil {
		t.Fatal("rotated file should no longer open with old key")
	}

	// Second run is a no-op: the rotated file now matches the new key.
	stats = rotate(root, oldKey, newKey)
	if stats.Rotated != 0 || stats.AlreadyRotated != 2 || stats.Failed != 0 {
		t.Fatalf("second stats = %+v", stats)
	}
	gotPlain, err := os.ReadFile(plainPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotPlain, []byte{0xFF, 0xD8, 0xFF, 0xE0}) {
		t.Fatal("plaintext file must be left untouched")
	}
}

func TestRotate_OldEqualsNewIsNoop(t *testing.T) {
	root := t.TempDir()
	key := testKey(t, 0x77)
	var enc bytes.Buffer
	if err := key.EncryptToFile(&enc, bytes.NewReader([]byte("same-key file"))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "same.bin")
	if err := os.WriteFile(path, enc.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stats := rotate(root, key, key)
	if stats.Rotated != 0 || stats.AlreadyRotated != 1 || stats.Failed != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("already-rotated file was rewritten when old and new keys match")
	}
}

func TestRotate_CorruptHeaderFails(t *testing.T) {
	root := t.TempDir()
	oldKey := testKey(t, 0x33)
	newKey := testKey(t, 0x44)
	path := filepath.Join(root, "bad.bin")
	// PRE1 magic followed by garbage header.
	raw := append([]byte("PRE1"), bytes.Repeat([]byte{0xAB}, headerLen-4)...)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	stats := rotate(root, oldKey, newKey)
	if stats.Failed != 1 || stats.Rotated != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}
