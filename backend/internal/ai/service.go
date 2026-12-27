package ai

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ltless/prism/internal/db"
	mediaS "github.com/ltless/prism/internal/media"
)

// ErrUnavailable is returned when the bundled AI runtime/models are absent.
var ErrUnavailable = errors.New("ai unavailable")

const (
	jobStatusPending    = "pending"
	jobStatusProcessing = "processing"
	jobStatusDone       = "done"
	jobStatusFailed     = "failed"

	jobKindImage = "image"
	jobKindVideo = "video"
	// mediaJobKindsSQL matches the job kinds the worker processes.
	mediaJobKindsSQL = "('image', 'video')"
	// maxStoredTags bounds tag rows per media item (RAM++ can fire many weak
	// tags on busy scenes; 64 keeps storage and list queries predictable).
	maxStoredTags = 64
	drainBatch    = 16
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

// Service owns the lazy AI pipelines, the persistent job worker, and the
// in-memory embedding index used for semantic search.
type Service struct {
	cfg     Config
	pool    *db.TenantPool
	global  *sql.DB
	storage *mediaS.Storage

	workerMgr *Manager
	searchMgr *Manager
	index     *embeddingIndex

	notify    chan struct{}
	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once

	started   bool
	mu        sync.Mutex
	available atomic.Bool
}

// NewService constructs the AI service. Call Start to run the background
// worker and backfill existing images.
func NewService(cfg Config, pool *db.TenantPool, global *sql.DB, storage *mediaS.Storage) *Service {
	return &Service{
		cfg:       cfg,
		pool:      pool,
		global:    global,
		storage:   storage,
		workerMgr: NewWorkerManager(cfg),
		searchMgr: NewSearchManager(cfg),
		index:     newEmbeddingIndex(),
		notify:    make(chan struct{}, 1),
		stop:      make(chan struct{}),
		done:      make(chan struct{}),
	}
}

// Available reports whether the AI models/runtime were found at startup.
func (s *Service) Available() bool {
	return s != nil && s.available.Load()
}

// Start launches the background worker. When the bundled models/runtime are
// missing the service stays disabled and callers fall back to keyword search.
func (s *Service) Start() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	if !s.cfg.ModelsAvailable() {
		s.mu.Unlock()
		log.Printf("[ai] disabled: bundled models/runtime not found (models=%q runtime=%q)", s.cfg.ModelsDir, s.cfg.RuntimeDir)
		close(s.done)
		return
	}
	s.available.Store(true)
	s.mu.Unlock()
	go s.run()
}

// Close stops the worker and unloads the AI runtime. Safe to call more than
// once.
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	started := s.started
	s.mu.Unlock()
	s.closeOnce.Do(func() { close(s.stop) })
	if started {
		<-s.done
	}
}

// Notify wakes the worker after a new job is queued.
func (s *Service) Notify() {
	if s == nil {
		return
	}
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// EnqueueMedia queues (or re-queues, after an edit) one image or video for
// tagging + embedding. The job kind follows the media row's mime_type. It is a
// no-op when AI is disabled or the row is missing/unsupported.
func (s *Service) EnqueueMedia(ctx context.Context, userID, mediaID string) error {
	if s == nil || !s.Available() {
		return nil
	}
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	res, err := tdb.Exec(ctx, `INSERT INTO ai_jobs (media_id, user_id, kind, status, created_at)
		SELECT id, user_id,
			CASE WHEN mime_type LIKE 'video/%' THEN '`+jobKindVideo+`' ELSE '`+jobKindImage+`' END,
			'pending', $3
		FROM media
		WHERE user_id = $2 AND id = $1 AND (mime_type LIKE 'image/%' OR mime_type LIKE 'video/%')
		ON CONFLICT (media_id, kind) DO UPDATE
		SET status = 'pending', attempts = 0, error = NULL, started_at = NULL, finished_at = NULL, created_at = EXCLUDED.created_at
		WHERE ai_jobs.status IN ('done', 'failed')`,
		mediaID, userID, time.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("enqueue ai job: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		s.Notify()
	}
	return nil
}

// EmbedQuery embeds a search query with CLIP text. The text pipeline is loaded
// on demand and released immediately afterwards, so no AI runtime stays
// resident between requests.
func (s *Service) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	if s == nil || !s.Available() {
		return nil, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p, err := s.searchMgr.Acquire()
	if err != nil {
		return nil, fmt.Errorf("load search pipeline: %w", err)
	}
	defer s.searchMgr.Release(p)
	return p.EmbedText(text)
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
		tdb, err := s.pool.Get(ctx, uid)
		if err != nil {
			log.Printf("[ai] backfill get tenant db: %v", err)
			continue
		}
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
		tdb.Close()
		if err != nil {
			log.Printf("[ai] backfill jobs: %v", err)
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			log.Printf("[ai] backfilled %d media jobs", n)
		}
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
		for {
			select {
			case <-s.stop:
				s.workerMgr.Release(p)
				return
			default:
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
				break
			}
			users, err = s.listUserIDs(ctx)
			if err != nil {
				log.Printf("[ai] refresh users: %v", err)
				break
			}
		}
		// Release immediately when the queue is empty: no idle AI runtime.
		s.workerMgr.Release(p)
		// Re-check in the outer loop in case a job landed while unloading;
		// if none, return and wait for the next Notify/tick.
		if !s.hasAnyPending(ctx) {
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

func (s *Service) processJob(ctx context.Context, tdb *db.TenantDB, userID string, job claimedJob, p *Pipeline) error {
	var filePath, mimeType string
	err := tdb.QueryRow(ctx,
		`SELECT file_path, mime_type FROM media WHERE user_id = $1 AND id = $2`,
		userID, job.MediaID).Scan(&filePath, &mimeType)
	if err == sql.ErrNoRows {
		return fmt.Errorf("media row not found")
	}
	if err != nil {
		return fmt.Errorf("load media: %w", err)
	}
	var res *ImageResult
	var faces []Face
	// Persist faces only after a successful detection run: videos and failed
	// detection attempts must not wipe faces stored by an earlier indexing.
	facesRun := false
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		var img image.Image
		img, err = s.decodeStoredImage(userID, filePath)
		if err != nil {
			return err
		}
		res, err = p.TagAndEmbedImage(img)
		if err == nil && p.FacesAvailable() {
			// Face detection is optional best-effort: a bad frame/face crop
			// should not fail the tags/embedding job.
			var ferr error
			faces, ferr = p.DetectFaces(img)
			if ferr != nil {
				log.Printf("[ai] job %d (media %s) face detection failed: %v", job.ID, job.MediaID, ferr)
				faces = nil
			} else {
				facesRun = true
			}
		}
	case strings.HasPrefix(mimeType, "video/"):
		res, err = s.processVideo(ctx, userID, filePath, p)
	default:
		return fmt.Errorf("unsupported mime type %q", mimeType)
	}
	if err != nil {
		return err
	}

	now := time.Now().UnixMilli()
	tx, err := tdb.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin persist: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM media_tags WHERE media_id = $1 AND user_id = $2`, job.MediaID, userID); err != nil {
		return fmt.Errorf("clear tags: %w", err)
	}
	if err := insertTags(ctx, tx, userID, job.MediaID, res.Tags); err != nil {
		return err
	}

	raw := EncodeEmbedding(res.Embedding)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO media_embeddings (media_id, user_id, model, dimensions, embedding, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (media_id) DO UPDATE
		 SET user_id = EXCLUDED.user_id, model = EXCLUDED.model,
		     dimensions = EXCLUDED.dimensions, embedding = EXCLUDED.embedding, updated_at = EXCLUDED.updated_at`,
		job.MediaID, userID, EmbeddingModel, len(res.Embedding), raw, now); err != nil {
		return fmt.Errorf("save embedding: %w", err)
	}

	if facesRun {
		if err := persistFaces(ctx, tx, userID, job.MediaID, faces, now); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE ai_jobs SET status = 'done', finished_at = $3, error = NULL WHERE id = $1 AND user_id = $2`,
		job.ID, userID, now); err != nil {
		return fmt.Errorf("mark job done: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit job: %w", err)
	}

	s.index.user(userID).upsert(job.MediaID, res.Embedding)
	return nil
}

type execContexter interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertTags(ctx context.Context, tx execContexter, userID, mediaID string, tags []Tag) error {
	if len(tags) == 0 {
		return nil
	}
	if len(tags) > maxStoredTags {
		tags = tags[:maxStoredTags]
	}
	seen := make(map[string]struct{}, len(tags))
	placeholders := make([]string, 0, len(tags))
	args := make([]any, 0, 2+len(tags)*3)
	args = append(args, mediaID, userID)
	idx := 3
	for _, t := range tags {
		name := strings.ToLower(strings.TrimSpace(t.Name))
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		category := "general"
		if cats := CategoriesForTag(name); len(cats) > 0 {
			category = cats[0]
		}
		placeholders = append(placeholders, fmt.Sprintf("($1, $2, $%d, $%d, $%d)", idx, idx+1, idx+2))
		args = append(args, name, t.Score, category)
		idx += 3
	}
	if len(placeholders) == 0 {
		return nil
	}
	q := `INSERT INTO media_tags (media_id, user_id, tag, score, category) VALUES ` + strings.Join(placeholders, ", ")
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("insert tags: %w", err)
	}
	return nil
}

// storedAbsPath resolves a media row's file_path to an absolute path under the
// tenant's media directory.
func (s *Service) storedAbsPath(userID, filePath string) (string, error) {
	absPath := filePath
	if !filepath.IsAbs(absPath) {
		if s.storage == nil {
			return "", errors.New("media storage not configured")
		}
		absPath = filepath.Join(s.storage.MediaDir(userID), filePath)
	}
	if resolved, err := filepath.Abs(absPath); err == nil {
		absPath = resolved
	}
	return absPath, nil
}

// decodeStoredImage decrypts the media file to a temp plaintext copy and
// decodes it. HEIC/HEIF/AVIF fall back to ffmpeg (400px JPEG) when available.
func (s *Service) decodeStoredImage(userID, filePath string) (image.Image, error) {
	absPath, err := s.storedAbsPath(userID, filePath)
	if err != nil {
		return nil, err
	}
	dec, err := s.storage.OpenDecryptedTemp(absPath)
	if err != nil {
		return nil, fmt.Errorf("decrypt media: %w", err)
	}
	defer dec.Close()

	img, err := DecodeImage(dec.Name())
	if err == nil {
		return img, nil
	}
	ext := strings.ToLower(filepath.Ext(filePath))
	if ext != ".heic" && ext != ".heif" && ext != ".avif" {
		return nil, err
	}
	tmp, terr := os.CreateTemp("", "prism-ai-*.jpg")
	if terr != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer mediaS.ShredAndRemove(tmpPath)
	if ferr := mediaS.GenerateImageThumbnailViaFFmpeg(dec.Name(), tmpPath); ferr != nil {
		return nil, fmt.Errorf("%v (ffmpeg fallback: %w)", err, ferr)
	}
	img, err = DecodeImage(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("decode ffmpeg fallback: %w", err)
	}
	return img, nil
}
