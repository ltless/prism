package ai

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/ltless/prism/internal/db"
)

func (s *Service) run() {
	defer close(s.done)
	s.backfill()
	s.drain()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-s.notify:
			s.drain()
		case <-ticker.C:
			s.drain()
		}
	}
}

func (s *Service) drain() {
	if s.pool == nil || s.global == nil || s.storage == nil {
		return
	}
	ctx := context.Background()
	for {
		select {
		case <-s.stop:
			return
		default:
		}
		users, err := s.listUserIDs(ctx)
		if err != nil {
			log.Printf("[ai] list users: %v", err)
			return
		}
		if !s.hasPending(ctx, users) {
			return
		}
		p, err := s.workerMgr.Acquire()
		if err != nil {
			log.Printf("[ai] load worker models: %v", err)
			return
		}
		s.drainWithPipeline(ctx, p)
		// Release immediately when the queue is empty: no idle AI runtime.
		s.workerMgr.Release(p)
		// Re-check in the outer loop in case a job landed while unloading;
		// if none, return and wait for the next Notify/tick.
		if !s.hasAnyPending(ctx) {
			return
		}
	}
}

// drainWithPipeline processes pending jobs across all users until the queue is
// empty or stop is signalled; the caller owns the pipeline lifecycle.
func (s *Service) drainWithPipeline(ctx context.Context, p *Pipeline) {
	for {
		select {
		case <-s.stop:
			return
		default:
		}
		users, err := s.listUserIDs(ctx)
		if err != nil {
			log.Printf("[ai] list users: %v", err)
			return
		}
		processed := 0
		for _, uid := range users {
			n, err := s.processUserBatch(ctx, uid, p, drainBatch)
			if err != nil {
				log.Printf("[ai] process user %s: %v", uid, err)
			}
			processed += n
		}
		if processed == 0 {
			return
		}
	}
}

func (s *Service) hasPending(ctx context.Context, users []string) bool {
	for _, uid := range users {
		tdb, err := s.pool.Get(ctx, uid)
		if err != nil {
			continue
		}
		var exists bool
		err = tdb.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM ai_jobs WHERE user_id = $1 AND status = 'pending' AND kind IN `+mediaJobKindsSQL+`)`,
			uid).Scan(&exists)
		tdb.Close()
		if err == nil && exists {
			return true
		}
	}
	return false
}

func (s *Service) hasAnyPending(ctx context.Context) bool {
	users, err := s.listUserIDs(ctx)
	if err != nil {
		return false
	}
	return s.hasPending(ctx, users)
}

type claimedJob struct {
	ID       int64
	MediaID  string
	Attempts int
}

func (s *Service) processUserBatch(ctx context.Context, userID string, p *Pipeline, limit int) (int, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	rows, err := tdb.Query(ctx, `WITH claimed AS (
			SELECT id FROM ai_jobs
			WHERE user_id = $1 AND status = 'pending' AND kind IN `+mediaJobKindsSQL+`
			ORDER BY id
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		UPDATE ai_jobs j
		SET status = 'processing', started_at = $3, attempts = j.attempts + 1
		FROM claimed c
		WHERE j.id = c.id
		RETURNING j.id, j.media_id, j.attempts`,
		userID, limit, time.Now().UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("claim jobs: %w", err)
	}
	var jobs []claimedJob
	for rows.Next() {
		var j claimedJob
		if err := rows.Scan(&j.ID, &j.MediaID, &j.Attempts); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan job: %w", err)
		}
		jobs = append(jobs, j)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("iterate jobs: %w", err)
	}
	rows.Close()

	for _, job := range jobs {
		if err := s.processJob(ctx, tdb, userID, job, p); err != nil {
			log.Printf("[ai] job %d (media %s) failed: %v", job.ID, job.MediaID, err)
			s.failJob(ctx, tdb, userID, job, err)
		}
	}
	return len(jobs), nil
}

func (s *Service) failJob(ctx context.Context, tdb *db.TenantDB, userID string, job claimedJob, cause error) {
	msg := cause.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	if _, err := tdb.Exec(ctx,
		`UPDATE ai_jobs SET status = 'failed', finished_at = $3, error = $4 WHERE id = $1 AND user_id = $2`,
		job.ID, userID, time.Now().UnixMilli(), msg); err != nil {
		log.Printf("[ai] mark job %d failed: %v", job.ID, err)
	}
}
