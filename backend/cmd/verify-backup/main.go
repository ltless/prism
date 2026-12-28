package main

import (
	"errors"
	"flag"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/ltless/prism/internal/config"
	mw "github.com/ltless/prism/internal/media"
)

// verify-backup walks a storage directory and authenticates every encrypted
// media file with ENCRYPTION_MASTER_KEY. A healthy backup must open with the
// key you actually saved alongside it; this command proves that before you
// need it during a restore.
func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	mk, err := mw.LoadMasterKey(cfg.EncryptionMasterKey)
	if err != nil {
		log.Fatalf("invalid encryption master key: %v", err)
	}

	storageFlag := flag.String("storage", "", "storage directory to verify (default STORAGE_PATH)")
	allowPlaintext := flag.Bool("allow-plaintext", false, "exit 0 even when legacy plaintext files are found")
	flag.Parse()

	root := cfg.StoragePath
	if *storageFlag != "" {
		root = *storageFlag
	}
	if fi, err := os.Stat(root); err != nil {
		log.Fatalf("storage path %q: %v", root, err)
	} else if !fi.IsDir() {
		log.Fatalf("storage path %q is not a directory", root)
	}

	stats := verify(root, mk)
	log.Printf("done: %d files (%d verified, %d plaintext, %d failed)",
		stats.Files, stats.Verified, stats.Plaintext, stats.Failed)
	if stats.Failed > 0 || (stats.Plaintext > 0 && !*allowPlaintext) {
		os.Exit(1)
	}
}

type verifyStats struct {
	Files     int64
	Verified  int64
	Plaintext int64
	Failed    int64
}

func verify(root string, mk *mw.MasterKey) verifyStats {
	start := time.Now()
	var stats verifyStats
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			stats.Failed++
			log.Printf("FAILED %s: %v", path, err)
			return nil
		}
		if info.IsDir() {
			return nil
		}
		stats.Files++
		switch err := verifyFile(path, mk); {
		case errors.Is(err, errPlaintext):
			stats.Plaintext++
		case err != nil:
			stats.Failed++
			log.Printf("FAILED %s: %v", path, err)
		default:
			stats.Verified++
		}
		if stats.Files%100 == 0 {
			log.Printf("progress: %d files, %d verified, %d plaintext, %d failed (%s elapsed)",
				stats.Files, stats.Verified, stats.Plaintext, stats.Failed, time.Since(start).Round(time.Second))
		}
		return nil
	})
	if err != nil {
		stats.Failed++
		log.Printf("walk %q: %v", root, err)
	}
	return stats
}

var errPlaintext = &plaintextError{}

type plaintextError struct{}

func (*plaintextError) Error() string { return "not encrypted (legacy plaintext)" }

func verifyFile(path string, mk *mw.MasterKey) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()

	header := make([]byte, 4)
	n, readErr := io.ReadFull(src, header)
	if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
		return errPlaintext
	}
	if readErr != nil {
		return readErr
	}
	if !mw.IsEncrypted(header[:n]) {
		return errPlaintext
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return mk.VerifyReader(src)
}
