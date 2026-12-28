package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"github.com/ltless/prism/internal/audit"
	"github.com/ltless/prism/internal/db"
	"github.com/ltless/prism/internal/dbtest"
	"github.com/ltless/prism/internal/vault"
)

func TestRequeuePendingProcessingRecoversStaleRows(t *testing.T) {
	sqlDB := dbtest.NewDB(t)
	if _, err := sqlDB.Exec(
		"INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"test-user", "testuser", "hash", "admin"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	pool := db.NewTenantPool(sqlDB)
	svc := NewService(pool, nil)
	svc.SetGlobalDB(&db.GlobalDB{DB: sqlDB})
	storage := newTestStorage(t.TempDir())
	h := NewHandler(svc, storage, "test-nuke-token", vault.NewManager("test-secret"), audit.NewRecorder(nil))

	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 100, G: 140, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	filename, _, _, err := storage.SaveFileFromBytes("test-user", buf.Bytes(), "requeue.jpg")
	if err != nil {
		t.Fatalf("save media: %v", err)
	}

	status := processingProcessing
	item, dup, err := svc.Create(context.Background(), "test-user", "", filename, "Requeue", "image/jpeg",
		"requeue-hash", int64(buf.Len()), nil, nil, nil, nil, nil, &status)
	if err != nil || dup {
		t.Fatalf("create media: dup=%v err=%v", dup, err)
	}
	old := time.Now().Add(-time.Hour).Unix()
	tdb, err := pool.Get(context.Background(), "test-user")
	if err != nil {
		t.Fatalf("get tenant: %v", err)
	}
	if _, err := tdb.Exec(context.Background(),
		`UPDATE media SET updated_at = $1 WHERE user_id = 'test-user' AND id = $2`, old, item.ID); err != nil {
		t.Fatalf("age media row: %v", err)
	}
	tdb.Close()

	n, err := h.RequeuePendingProcessing(context.Background())
	if err != nil {
		t.Fatalf("RequeuePendingProcessing: %v", err)
	}
	if n != 1 {
		t.Fatalf("requeued %d, want 1", n)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := svc.Get(context.Background(), "test-user", item.ID)
		if err != nil {
			t.Fatalf("get media: %v", err)
		}
		if got.TranscodeStatus != nil && *got.TranscodeStatus == processingDone {
			if got.Width == nil || *got.Width != 64 || got.Height == nil || *got.Height != 48 {
				t.Fatalf("processed dimensions = %v x %v, want 64x48", got.Width, got.Height)
			}
			break
		}
		if got.TranscodeStatus != nil && *got.TranscodeStatus == processingFailed {
			t.Fatalf("processing failed unexpectedly")
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for done, status=%v", got.TranscodeStatus)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestRequeuePendingProcessingSkipsFreshRows(t *testing.T) {
	sqlDB := dbtest.NewDB(t)
	if _, err := sqlDB.Exec(
		"INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"test-user", "testuser", "hash", "admin"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	svc := NewService(db.NewTenantPool(sqlDB), nil)
	svc.SetGlobalDB(&db.GlobalDB{DB: sqlDB})
	h := NewHandler(svc, newTestStorage(t.TempDir()), "nuke", vault.NewManager("test-secret"), audit.NewRecorder(nil))

	status := processingPending
	if _, _, err := svc.Create(context.Background(), "test-user", "", "fresh.jpg", "Fresh", "image/jpeg",
		"fresh-hash", 100, nil, nil, nil, nil, nil, &status); err != nil {
		t.Fatalf("create media: %v", err)
	}
	n, err := h.RequeuePendingProcessing(context.Background())
	if err != nil {
		t.Fatalf("RequeuePendingProcessing: %v", err)
	}
	if n != 0 {
		t.Fatalf("requeued %d fresh rows, want 0", n)
	}
}

func TestRunTrashRetentionPurgesOnlyExpiredTrash(t *testing.T) {
	sqlDB := dbtest.NewDB(t)
	if _, err := sqlDB.Exec(
		"INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"test-user", "testuser", "hash", "admin"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	pool := db.NewTenantPool(sqlDB)
	svc := NewService(pool, nil)
	svc.SetGlobalDB(&db.GlobalDB{DB: sqlDB})
	h := NewHandler(svc, newTestStorage(t.TempDir()), "nuke", vault.NewManager("test-secret"), audit.NewRecorder(nil))

	create := func(hash string) string {
		it, dup, err := svc.Create(context.Background(), "test-user", "", hash+".jpg", hash, "image/jpeg",
			hash, 100, nil, nil, nil, nil, nil, nil)
		if err != nil || dup {
			t.Fatalf("create %s: dup=%v err=%v", hash, dup, err)
		}
		return it.ID
	}
	oldTrash := create("old-trash")
	freshTrash := create("fresh-trash")
	oldKeep := create("old-keep")

	tdb, err := pool.Get(context.Background(), "test-user")
	if err != nil {
		t.Fatalf("get tenant: %v", err)
	}
	oldSeconds := time.Now().Add(-31 * 24 * time.Hour).Unix()
	if _, err := tdb.Exec(context.Background(),
		`UPDATE media SET is_trash = TRUE, updated_at = $1 WHERE user_id = 'test-user' AND id = $2`,
		oldSeconds, oldTrash); err != nil {
		t.Fatalf("age old trash: %v", err)
	}
	if _, err := tdb.Exec(context.Background(),
		`UPDATE media SET is_trash = TRUE WHERE user_id = 'test-user' AND id = $1`, freshTrash); err != nil {
		t.Fatalf("trash fresh: %v", err)
	}
	if _, err := tdb.Exec(context.Background(),
		`UPDATE media SET updated_at = $1 WHERE user_id = 'test-user' AND id = $2`,
		oldSeconds, oldKeep); err != nil {
		t.Fatalf("age keep: %v", err)
	}
	tdb.Close()

	n, err := h.RunTrashRetention(context.Background())
	if err != nil {
		t.Fatalf("RunTrashRetention: %v", err)
	}
	if n != 1 {
		t.Fatalf("purged %d, want 1", n)
	}
	for _, tc := range []struct {
		id   string
		want bool
	}{
		{oldTrash, false},
		{freshTrash, true},
		{oldKeep, true},
	} {
		_, err := svc.Get(context.Background(), "test-user", tc.id)
		if tc.want && err != nil {
			t.Fatalf("row %s should survive: %v", tc.id, err)
		}
		if !tc.want && err == nil {
			t.Fatalf("row %s should have been purged", tc.id)
		}
	}
}
