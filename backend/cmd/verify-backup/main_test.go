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

func TestVerify_ValidCorruptAndPlaintext(t *testing.T) {
	root := t.TempDir()
	mk := testKey(t, 0x55)
	var good bytes.Buffer
	if err := mk.EncryptToFile(&good, bytes.NewReader(bytes.Repeat([]byte("ok"), 1000))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "good.bin"), good.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	// Corrupted chunk byte must fail authentication.
	bad := append([]byte(nil), good.Bytes()...)
	bad[len(bad)-1] ^= 0xFF
	if err := os.WriteFile(filepath.Join(root, "bad.bin"), bad, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "plain.bin"), []byte("plaintext"), 0o644); err != nil {
		t.Fatal(err)
	}

	stats := verify(root, mk)
	if stats.Files != 3 || stats.Verified != 1 || stats.Failed != 1 || stats.Plaintext != 1 {
		t.Fatalf("stats = %+v", stats)
	}

	// Wrong master key fails every encrypted file.
	stats = verify(root, testKey(t, 0x66))
	if stats.Verified != 0 || stats.Failed != 2 {
		t.Fatalf("wrong-key stats = %+v", stats)
	}
}
