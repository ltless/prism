package ai

import (
	"context"
	"fmt"
	"testing"

	"github.com/ltless/prism/internal/db"
	"github.com/ltless/prism/internal/dbtest"
)

func setupAIDB(t *testing.T) (*db.TenantPool, *db.TenantDB, string) {
	t.Helper()
	sqlDB := dbtest.NewDB(t)
	const uid = "ai-user"
	if _, err := sqlDB.Exec("INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		uid, "aiuser", "hash", "user"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	pool := db.NewTenantPool(sqlDB)
	tdb, err := pool.Get(context.Background(), uid)
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	if _, err := tdb.Exec(context.Background(), `INSERT INTO media (id, user_id, title, file_path, mime_type, size, hash, created_at, updated_at)
		VALUES ('m1', $1, 'Dog', 'dog.jpg', 'image/jpeg', 100, 'hash1', 1, 1)`, uid); err != nil {
		_ = tdb.Close()
		t.Fatalf("insert media: %v", err)
	}
	t.Cleanup(func() { _ = tdb.Close() })
	return pool, tdb, uid
}

func TestInsertTagsNormalizesDedupesCapsAndCategorizes(t *testing.T) {
	_, tdb, uid := setupAIDB(t)
	ctx := context.Background()
	tx, err := tdb.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback()

	tags := make([]Tag, 0, maxStoredTags+4)
	tags = append(tags, Tag{Name: "  DOG ", Score: 0.9}, Tag{Name: "dog", Score: 0.8})
	for i := 2; i < maxStoredTags+4; i++ {
		tags = append(tags, Tag{Name: fmt.Sprintf("tag-%02d", i), Score: 0.5})
	}
	if err := insertTags(ctx, tx, uid, "m1", tags); err != nil {
		t.Fatalf("insertTags: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	var count int
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM media_tags WHERE media_id = $1`, "m1").Scan(&count); err != nil {
		t.Fatalf("count tags: %v", err)
	}
	// The duplicate "dog" collapses, leaving 62 tags from the capped slice + dog.
	if count != maxStoredTags-1 {
		t.Fatalf("expected %d stored tags after dedupe, got %d", maxStoredTags-1, count)
	}
	var dogCount int
	var category string
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*), MIN(category) FROM media_tags WHERE media_id = $1 AND tag = 'dog'`, "m1").Scan(&dogCount, &category); err != nil {
		t.Fatalf("query dog tag: %v", err)
	}
	if dogCount != 1 || category != "animal" {
		t.Fatalf("dog tags count=%d category=%q, want 1/animal", dogCount, category)
	}
	var capped int
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM media_tags WHERE media_id = $1 AND tag = 'tag-64'`, "m1").Scan(&capped); err != nil {
		t.Fatalf("query capped tag: %v", err)
	}
	if capped != 0 {
		t.Fatal("tags beyond the per-image cap should not be stored")
	}
}

func TestService_EnqueueImageUpsertsDoneAndStatus(t *testing.T) {
	pool, tdb, uid := setupAIDB(t)
	svc := NewService(Config{}, pool, nil, nil)
	svc.available.Store(true)
	defer svc.Close()
	ctx := context.Background()

	if err := svc.EnqueueImage(ctx, uid, "m1"); err != nil {
		t.Fatalf("EnqueueImage: %v", err)
	}
	// Duplicate enqueue while pending is a no-op.
	if err := svc.EnqueueImage(ctx, uid, "m1"); err != nil {
		t.Fatalf("EnqueueImage again: %v", err)
	}
	var status, errText string
	var attempts int
	if err := tdb.QueryRow(ctx, `SELECT status, attempts, COALESCE(error, '') FROM ai_jobs WHERE media_id = $1 AND kind = $2`,
		"m1", jobKindImage).Scan(&status, &attempts, &errText); err != nil {
		t.Fatalf("query job: %v", err)
	}
	if status != jobStatusPending || attempts != 0 || errText != "" {
		t.Fatalf("unexpected pending job: status=%q attempts=%d error=%q", status, attempts, errText)
	}

	if _, err := tdb.Exec(ctx, `UPDATE ai_jobs SET status = 'failed', attempts = 3, error = 'boom' WHERE media_id = $1`, "m1"); err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	if err := svc.EnqueueImage(ctx, uid, "m1"); err != nil {
		t.Fatalf("requeue: %v", err)
	}
	if err := tdb.QueryRow(ctx, `SELECT status, attempts, COALESCE(error, '') FROM ai_jobs WHERE media_id = $1`,
		"m1").Scan(&status, &attempts, &errText); err != nil {
		t.Fatalf("query requeued job: %v", err)
	}
	if status != jobStatusPending || attempts != 0 || errText != "" {
		t.Fatalf("requeue did not reset job: status=%q attempts=%d error=%q", status, attempts, errText)
	}

	st, err := svc.Status(ctx, uid)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !st.Available || st.Images != 1 || st.Pending != 1 || st.Total != 1 || st.Indexed != 0 {
		t.Fatalf("unexpected status: %+v", st)
	}
}
