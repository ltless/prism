package main

import (
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/ltless/prism/internal/config"
	mw "github.com/ltless/prism/internal/media"
)

// PRE1 header layout: magic (4) + wrap nonce (12) + wrapped DEK (32+16).
const headerLen = 4 + 12 + 32 + 16

// rotate-key rewraps every PRE1 file's data key from the current
// ENCRYPTION_MASTER_KEY to a new key without touching file ciphertext. Only
// the 64-byte header of each file changes, so rotation is fast even for large
// video libraries. It is idempotent: files already wrapped with the new key
// are reported as skipped.
func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	oldKey, err := mw.LoadMasterKey(cfg.EncryptionMasterKey)
	if err != nil {
		log.Fatalf("invalid encryption master key: %v", err)
	}

	storageFlag := flag.String("storage", "", "storage directory to rotate (default STORAGE_PATH)")
	newKeyHex := flag.String("new-key", os.Getenv("NEW_ENCRYPTION_MASTER_KEY"), "new 32-byte master key as 64 hex characters")
	flag.Parse()

	newKey, err := parseHexKey(*newKeyHex)
	if err != nil {
		log.Fatalf("new key: %v", err)
	}
	root := cfg.StoragePath
	if *storageFlag != "" {
		root = *storageFlag
	}
	if fi, err := os.Stat(root); err != nil {
		log.Fatalf("storage path %q: %v", root, err)
	} else if !fi.IsDir() {
		log.Fatalf("storage path %q is not a directory", root)
	}

	stats := rotate(root, oldKey, newKey)
	log.Printf("done: %d files (%d rotated, %d already-rotated, %d plaintext skipped, %d failed)",
		stats.Files, stats.Rotated, stats.AlreadyRotated, stats.Plaintext, stats.Failed)
	if stats.Failed > 0 {
		os.Exit(1)
	}
}

func parseHexKey(raw string) (*mw.MasterKey, error) {
	if len(raw) != 64 {
		return nil, fmt.Errorf("must be 64 hex characters (32 bytes), got %d chars", len(raw))
	}
	b, err := hex.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("must be valid hex: %w", err)
	}
	return mw.LoadMasterKey(b)
}

type rotateStats struct {
	Files          int64
	Rotated        int64
	AlreadyRotated int64
	Plaintext      int64
	Failed         int64
}

func rotate(root string, oldKey, newKey *mw.MasterKey) rotateStats {
	start := time.Now()
	var stats rotateStats
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			stats.Failed++
			log.Printf("ERROR %s: %v", path, err)
			return nil
		}
		if info.IsDir() {
			return nil
		}
		stats.Files++
		if err := rotateFile(path, info, oldKey, newKey, &stats); err != nil {
			stats.Failed++
			log.Printf("ERROR %s: %v", path, err)
		}
		if stats.Files%100 == 0 {
			log.Printf("progress: %d files, %d rotated, %d skipped, %d failed (%s elapsed)",
				stats.Files, stats.Rotated, stats.AlreadyRotated, stats.Failed, time.Since(start).Round(time.Second))
		}
		return nil
	})
	if err != nil {
		stats.Failed++
		log.Printf("walk %q: %v", root, err)
	}
	return stats
}

func rotateFile(path string, info os.FileInfo, oldKey, newKey *mw.MasterKey, stats *rotateStats) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()

	header := make([]byte, headerLen)
	n, readErr := io.ReadFull(src, header[:4])
	if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
		// Empty or too short to carry a header: legacy plaintext.
		stats.Plaintext++
		return nil
	}
	if readErr != nil {
		return readErr
	}
	if !mw.IsEncrypted(header[:n]) {
		stats.Plaintext++
		return nil
	}
	if _, err := io.ReadFull(src, header[4:]); err != nil {
		return errors.New("truncated PRE1 header")
	}

	// Check the new key first so a re-run (including when old and new keys are
	// the same) treats already-rotated files as a no-op instead of rewrapping.
	if newKey.VerifyHeader(header) == nil {
		stats.AlreadyRotated++
		return nil
	}
	if err := oldKey.VerifyHeader(header); err != nil {
		return errors.New("header cannot be opened by old or new master key")
	}
	newHeader, err := mw.RewrapHeader(oldKey, newKey, header)
	if err != nil {
		return err
	}

	tmpPath := filepath.Join(filepath.Dir(path), ".rotate-"+uuid.NewString()+".tmp")
	tmp, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}
	if _, err := tmp.Write(newHeader); err != nil {
		cleanup()
		return err
	}
	if _, err := io.Copy(tmp, src); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	// Windows refuses to replace an open file; close source first.
	if err := src.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := mw.ReplaceFile(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	stats.Rotated++
	return nil
}
