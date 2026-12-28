package ai

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/ltless/prism/internal/db"
)

// Status reports per-user AI indexing progress for the UI.
type Status struct {
	Available  bool `json:"available"`
	Images     int  `json:"images"`
	Videos     int  `json:"videos"`
	Indexed    int  `json:"indexed"`
	Pending    int  `json:"pending"`
	Processing int  `json:"processing"`
	Done       int  `json:"done"`
	Failed     int  `json:"failed"`
	Total      int  `json:"total"`
}

// Status returns per-user indexing progress.
func (s *Service) Status(ctx context.Context, userID string) (*Status, error) {
	st := &Status{Available: s.Available()}
	if s == nil || s.pool == nil {
		return st, nil
	}
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	if err := tdb.QueryRow(ctx,
		`SELECT COUNT(*) FROM media WHERE user_id = $1 AND mime_type LIKE 'image/%'`, userID).Scan(&st.Images); err != nil {
		return nil, fmt.Errorf("count images: %w", err)
	}
	if err := tdb.QueryRow(ctx,
		`SELECT COUNT(*) FROM media WHERE user_id = $1 AND mime_type LIKE 'video/%'`, userID).Scan(&st.Videos); err != nil {
		return nil, fmt.Errorf("count videos: %w", err)
	}
	if err := tdb.QueryRow(ctx,
		`SELECT COUNT(*) FROM media_embeddings WHERE user_id = $1 AND model = $2`, userID, EmbeddingModel).Scan(&st.Indexed); err != nil {
		return nil, fmt.Errorf("count embeddings: %w", err)
	}
	if err := tdb.QueryRow(ctx, `SELECT
			COUNT(*) FILTER (WHERE status = 'pending'),
			COUNT(*) FILTER (WHERE status = 'processing'),
			COUNT(*) FILTER (WHERE status = 'done'),
			COUNT(*) FILTER (WHERE status = 'failed'),
			COUNT(*)
		FROM ai_jobs WHERE user_id = $1 AND kind IN `+mediaJobKindsSQL, userID).
		Scan(&st.Pending, &st.Processing, &st.Done, &st.Failed, &st.Total); err != nil {
		return nil, fmt.Errorf("count ai jobs: %w", err)
	}
	return st, nil
}

func (s *Service) listUserIDs(ctx context.Context) ([]string, error) {
	if s.global == nil {
		return nil, errors.New("global db not configured")
	}
	rows, err := s.global.QueryContext(ctx, `SELECT id FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// backfill runs once on startup: resets jobs left processing by a crash and
// queues every existing image or video that has never had an AI job.
func (s *Service) backfill() {
	ctx := context.Background()
	users, err := s.listUserIDs(ctx)
	if err != nil {
		log.Printf("[ai] backfill list users: %v", err)
		return
	}
	for _, uid := range users {
		select {
		case <-s.stop:
			return
		default:
		}
		s.backfillUser(ctx, uid)
	}
}

func (s *Service) backfillUser(ctx context.Context, uid string) {
	tdb, err := s.pool.Get(ctx, uid)
	if err != nil {
		log.Printf("[ai] backfill get tenant db: %v", err)
		return
	}
	defer tdb.Close()

	if _, err := tdb.Exec(ctx,
		`UPDATE ai_jobs SET status = 'pending', started_at = NULL WHERE user_id = $1 AND status = 'processing'`,
		uid); err != nil {
		log.Printf("[ai] reset stale jobs: %v", err)
	}
	if s.cfg.FaceModelsAvailable() {
		if n, merr := s.migrateLegacyFaces(ctx, tdb, uid); merr != nil {
			log.Printf("[ai] migrate legacy faces: %v", merr)
		} else if n > 0 {
			log.Printf("[ai] dropped %d legacy face embeddings; requeued image jobs for %s", n, uid)
		}
	}
	res, err := tdb.Exec(ctx, `INSERT INTO ai_jobs (media_id, user_id, kind, status, created_at)
		SELECT id, $1,
			CASE WHEN mime_type LIKE 'video/%' THEN '`+jobKindVideo+`' ELSE '`+jobKindImage+`' END,
			'pending', $2 FROM media
		WHERE user_id = $1 AND (mime_type LIKE 'image/%' OR mime_type LIKE 'video/%')
		ON CONFLICT (media_id, kind) DO NOTHING`,
		uid, time.Now().UnixMilli())
	if err != nil {
		log.Printf("[ai] backfill jobs: %v", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		log.Printf("[ai] backfilled %d media jobs", n)
	}
}

// migrateLegacyFaces drops face embeddings from an older recognizer (SFace
// stored 128-d vectors; ArcFace stores 512-d) together with their people
// clusters and requeues finished image jobs so the worker rebuilds them with
// the current model. Returns the number of legacy faces removed.
func (s *Service) migrateLegacyFaces(ctx context.Context, tdb *db.TenantDB, userID string) (int, error) {
	var legacy int
	if err := tdb.QueryRow(ctx,
		`SELECT COUNT(*) FROM media_faces WHERE user_id = $1 AND octet_length(embedding) <> $2`,
		userID, faceEmbeddingDimensions*4).Scan(&legacy); err != nil {
		return 0, fmt.Errorf("count legacy faces: %w", err)
	}
	if legacy == 0 {
		return 0, nil
	}
	tx, err := tdb.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin legacy face migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_faces WHERE user_id = $1`, userID); err != nil {
		return 0, fmt.Errorf("delete legacy faces: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM people WHERE user_id = $1`, userID); err != nil {
		return 0, fmt.Errorf("delete legacy people: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE ai_jobs SET status = 'pending', attempts = 0, error = NULL,
		 started_at = NULL, finished_at = NULL
		 WHERE user_id = $1 AND kind = '`+jobKindImage+`' AND status IN ('done', 'failed')`,
		userID); err != nil {
		return 0, fmt.Errorf("requeue image jobs: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit legacy face migration: %w", err)
	}
	return legacy, nil
}
