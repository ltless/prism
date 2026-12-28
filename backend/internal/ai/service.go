package ai

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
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
