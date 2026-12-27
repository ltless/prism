package ai

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/ltless/prism/internal/db"
	"github.com/ltless/prism/internal/dbtest"
)

func setupAIDB(t *testing.T) (*db.TenantPool, *db.TenantDB, *sql.DB, string) {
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
	return pool, tdb, sqlDB, uid
}

func TestInsertTagsNormalizesDedupesCapsAndCategorizes(t *testing.T) {
	_, tdb, _, uid := setupAIDB(t)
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

func TestService_RankSimilarUsesPersistedEmbeddingsWithoutRuntime(t *testing.T) {
	pool, tdb, _, uid := setupAIDB(t)
	ctx := context.Background()

	for _, id := range []string{"m2", "m3", "m4"} {
		if _, err := tdb.Exec(ctx, `INSERT INTO media (id, user_id, title, file_path, mime_type, size, hash, created_at, updated_at)
			VALUES ($1, $2, $3, $4, 'image/jpeg', 100, $5, 2, 2)`,
			id, uid, id, id+".jpg", "hash-"+id); err != nil {
			t.Fatalf("insert media %s: %v", id, err)
		}
	}
	store := func(id string, vec []float32) {
		t.Helper()
		if _, err := tdb.Exec(ctx, `INSERT INTO media_embeddings (media_id, user_id, model, dimensions, embedding, updated_at)
			VALUES ($1, $2, $3, $4, $5, 1)`,
			id, uid, EmbeddingModel, EmbeddingDimensions, EncodeEmbedding(vec)); err != nil {
			t.Fatalf("insert embedding %s: %v", id, err)
		}
	}
	e0 := make([]float32, EmbeddingDimensions)
	e0[0] = 1
	e1 := make([]float32, EmbeddingDimensions)
	e1[1] = 1
	mixed := make([]float32, EmbeddingDimensions)
	mixed[0], mixed[1] = 0.8, 0.6
	store("m1", e0)
	store("m2", e0)
	store("m3", mixed)
	store("m4", e1)

	svc := NewService(Config{}, pool, nil, nil)
	if svc.Available() {
		t.Fatal("service should report unavailable without runtime assets")
	}
	hits, err := svc.RankSimilar(ctx, tdb, uid, "m1", []string{"m1", "m2", "m3", "m4", "missing"})
	if err != nil {
		t.Fatalf("RankSimilar: %v", err)
	}
	if len(hits) != 3 {
		t.Fatalf("expected 3 hits, got %d: %+v", len(hits), hits)
	}
	if hits[0].ID != "m2" || hits[1].ID != "m3" || hits[2].ID != "m4" {
		t.Fatalf("unexpected order: %+v", hits)
	}
	if hits[0].Score < 0.999 || hits[1].Score < 0.799 || hits[1].Score > 0.801 || hits[2].Score > 0.001 {
		t.Fatalf("unexpected scores: %+v", hits)
	}

	// Missing source embedding returns no hits rather than an error.
	none, err := svc.RankSimilar(ctx, tdb, uid, "missing", []string{"m1", "m2"})
	if err != nil || len(none) != 0 {
		t.Fatalf("missing source: hits=%+v err=%v", none, err)
	}
}

func TestService_EnqueueMediaKindsUpsertsDoneAndStatus(t *testing.T) {
	pool, tdb, _, uid := setupAIDB(t)
	ctx := context.Background()
	if _, err := tdb.Exec(ctx, `INSERT INTO media (id, user_id, title, file_path, mime_type, size, hash, created_at, updated_at)
		VALUES ('v1', $1, 'Clip', 'clip.mp4', 'video/mp4', 200, 'hashv1', 2, 2)`, uid); err != nil {
		t.Fatalf("insert video media: %v", err)
	}
	svc := NewService(Config{}, pool, nil, nil)
	svc.available.Store(true)
	defer svc.Close()

	if err := svc.EnqueueMedia(ctx, uid, "m1"); err != nil {
		t.Fatalf("EnqueueMedia image: %v", err)
	}
	if err := svc.EnqueueMedia(ctx, uid, "v1"); err != nil {
		t.Fatalf("EnqueueMedia video: %v", err)
	}
	// Duplicate enqueue while pending is a no-op.
	if err := svc.EnqueueMedia(ctx, uid, "m1"); err != nil {
		t.Fatalf("EnqueueMedia again: %v", err)
	}
	for _, tc := range []struct{ mediaID, kind string }{{"m1", jobKindImage}, {"v1", jobKindVideo}} {
		var status, errText string
		var attempts int
		if err := tdb.QueryRow(ctx, `SELECT status, attempts, COALESCE(error, '') FROM ai_jobs WHERE media_id = $1 AND kind = $2`,
			tc.mediaID, tc.kind).Scan(&status, &attempts, &errText); err != nil {
			t.Fatalf("query %s job: %v", tc.kind, err)
		}
		if status != jobStatusPending || attempts != 0 || errText != "" {
			t.Fatalf("unexpected %s job: status=%q attempts=%d error=%q", tc.kind, status, attempts, errText)
		}
	}
	// Unsupported mime rows are ignored.
	if _, err := tdb.Exec(ctx, `INSERT INTO media (id, user_id, title, file_path, mime_type, size, hash, created_at, updated_at)
		VALUES ('t1', $1, 'Note', 'note.txt', 'text/plain', 5, 'hasht1', 3, 3)`, uid); err != nil {
		t.Fatalf("insert unsupported media: %v", err)
	}
	if err := svc.EnqueueMedia(ctx, uid, "t1"); err != nil {
		t.Fatalf("EnqueueMedia unsupported: %v", err)
	}
	var jobCount int
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM ai_jobs WHERE media_id = 't1'`).Scan(&jobCount); err != nil {
		t.Fatalf("count unsupported jobs: %v", err)
	}
	if jobCount != 0 {
		t.Fatalf("unsupported media should not be queued, got %d jobs", jobCount)
	}

	if _, err := tdb.Exec(ctx, `UPDATE ai_jobs SET status = 'failed', attempts = 3, error = 'boom' WHERE media_id = $1`, "m1"); err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	if err := svc.EnqueueMedia(ctx, uid, "m1"); err != nil {
		t.Fatalf("requeue: %v", err)
	}
	var status, errText string
	var attempts int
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
	if !st.Available || st.Images != 1 || st.Videos != 1 || st.Pending != 2 || st.Total != 2 || st.Indexed != 0 {
		t.Fatalf("unexpected status: %+v", st)
	}
}

func TestService_BackfillQueuesImagesAndVideos(t *testing.T) {
	pool, tdb, sqlDB, uid := setupAIDB(t)
	ctx := context.Background()
	if _, err := tdb.Exec(ctx, `INSERT INTO media (id, user_id, title, file_path, mime_type, size, hash, created_at, updated_at)
		VALUES
			('v1', $1, 'New clip', 'new.mp4', 'video/mp4', 200, 'hashv1', 2, 2),
			('v2', $1, 'Old clip', 'old.mp4', 'video/mp4', 300, 'hashv2', 3, 3),
			('t1', $1, 'Note', 'note.txt', 'text/plain', 5, 'hasht1', 4, 4)`, uid); err != nil {
		t.Fatalf("insert media: %v", err)
	}
	// v2 already has a finished job; backfill must not requeue it.
	if _, err := tdb.Exec(ctx, `INSERT INTO ai_jobs (media_id, user_id, kind, status, attempts, created_at, finished_at)
		VALUES ('v2', $1, $2, 'done', 1, 1, 2)`, uid, jobKindVideo); err != nil {
		t.Fatalf("insert existing video job: %v", err)
	}

	svc := NewService(Config{}, pool, sqlDB, nil)
	svc.backfill()

	rows, err := tdb.Query(ctx, `SELECT media_id, kind, status, started_at FROM ai_jobs ORDER BY media_id`)
	if err != nil {
		t.Fatalf("query jobs: %v", err)
	}
	defer rows.Close()
	type jobRow struct {
		mediaID   string
		kind      string
		status    string
		startedAt sql.NullInt64
	}
	var got []jobRow
	for rows.Next() {
		var j jobRow
		if err := rows.Scan(&j.mediaID, &j.kind, &j.status, &j.startedAt); err != nil {
			t.Fatalf("scan job: %v", err)
		}
		got = append(got, j)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate jobs: %v", err)
	}
	want := []jobRow{
		{"m1", jobKindImage, jobStatusPending, sql.NullInt64{}},
		{"v1", jobKindVideo, jobStatusPending, sql.NullInt64{}},
		{"v2", jobKindVideo, "done", sql.NullInt64{}},
	}
	if len(got) != len(want) {
		t.Fatalf("jobs = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("job[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestMergeFrameResultsAveragesEmbeddingsAndMaxesTags(t *testing.T) {
	got := mergeFrameResults([]*ImageResult{
		{
			Tags:      []Tag{{Name: "Dog", Score: 0.6}, {Name: "beach", Score: 0.8}},
			Embedding: []float32{1, 0},
		},
		nil,
		{
			Tags:      []Tag{{Name: "dog", Score: 0.9}, {Name: "sunset", Score: 0.7}},
			Embedding: []float32{1, 0},
		},
		{
			Tags:      []Tag{{Name: "  ", Score: 0.99}, {Name: "Beach", Score: 0.5}},
			Embedding: []float32{0, 1},
		},
	})
	if len(got.Embedding) != 2 {
		t.Fatalf("embedding dims = %d, want 2", len(got.Embedding))
	}
	// Average of [1,0], [1,0], [0,1] -> [2/3, 1/3]; normalized -> [2/sqrt(5), 1/sqrt(5)].
	const eps = 1e-5
	if diff := got.Embedding[0] - 0.8944272; diff > eps || diff < -eps {
		t.Fatalf("embedding[0] = %f, want ~0.894427", got.Embedding[0])
	}
	if diff := got.Embedding[1] - 0.4472136; diff > eps || diff < -eps {
		t.Fatalf("embedding[1] = %f, want ~0.447214", got.Embedding[1])
	}
	wantTags := []Tag{{Name: "dog", Score: 0.9}, {Name: "beach", Score: 0.8}, {Name: "sunset", Score: 0.7}}
	if len(got.Tags) != len(wantTags) {
		t.Fatalf("tags = %+v, want %+v", got.Tags, wantTags)
	}
	for i, want := range wantTags {
		if got.Tags[i].Name != want.Name || got.Tags[i].Score != want.Score {
			t.Fatalf("tag[%d] = %+v, want %+v", i, got.Tags[i], want)
		}
	}

	empty := mergeFrameResults(nil)
	if len(empty.Tags) != 0 || empty.Embedding != nil {
		t.Fatalf("empty merge = %+v", empty)
	}
}
