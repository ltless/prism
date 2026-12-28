package media

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ErrQuotaExceeded is returned by CreateWithinQuota when an upload would push
// the user's total usage past their configured storage_limit.
var ErrQuotaExceeded = errors.New("storage quota exceeded")

// mediaExecer is the shared Exec surface of *db.TenantDB and *sql.Tx, so the
// media insert can run either directly or inside the quota transaction.
// (Both embed the database/sql ExecContext.)
type mediaExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// mediaInsert holds the fields needed to create one media row.
type mediaInsert struct {
	ID              string
	UserID          string
	Title           string
	FilePath        string
	MimeType        string
	Size            int64
	Width           *int
	Height          *int
	Hash            string
	FolderID        *string
	CapturedAt      *int64
	Metadata        *string
	Duration        *int
	TranscodeStatus *string
	Now             int64
}

// insertMedia inserts one media row, returning false when the hash conflict
// short-circuit (ON CONFLICT DO NOTHING) fired.
func insertMedia(ctx context.Context, e mediaExecer, m mediaInsert) (bool, error) {
	res, err := e.ExecContext(ctx,
		`INSERT INTO media (id, user_id, title, file_path, mime_type, size, width, height, hash, folder_id, captured_at, metadata, duration, transcode_status, created_at, updated_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		ON CONFLICT DO NOTHING`,
		m.ID, m.UserID, m.Title, m.FilePath, m.MimeType, m.Size, m.Width, m.Height, m.Hash, m.FolderID, m.CapturedAt, m.Metadata, m.Duration, m.TranscodeStatus, m.Now, m.Now,
	)
	if err != nil {
		return false, fmt.Errorf("insert media: %w", err)
	}
	rowsAffected, _ := res.RowsAffected()
	return rowsAffected > 0, nil
}

// newMediaInsert prepares a mediaInsert with generated id, timestamp,
// sanitized title and normalized folder id.
func newMediaInsert(userID, folderID, filePath, title, mimeType, hash string, size int64, width, height *int, capturedAt *int64, metadata *string, duration *int, transcodeStatus *string) mediaInsert {
	var fID *string
	if folderID != "" {
		fID = &folderID
	}
	return mediaInsert{
		ID:              uuid.New().String(),
		UserID:          userID,
		Title:           sanitizeTitle(title),
		FilePath:        filePath,
		MimeType:        mimeType,
		Size:            size,
		Width:           width,
		Height:          height,
		Hash:            hash,
		FolderID:        fID,
		CapturedAt:      capturedAt,
		Metadata:        metadata,
		Duration:        duration,
		TranscodeStatus: transcodeStatus,
		Now:             time.Now().Unix(),
	}
}

func (m mediaInsert) item() *MediaItem {
	return &MediaItem{
		ID:              m.ID,
		Title:           m.Title,
		FilePath:        m.FilePath,
		MimeType:        m.MimeType,
		Size:            m.Size,
		Hash:            m.Hash,
		FolderID:        m.FolderID,
		Duration:        m.Duration,
		TranscodeStatus: m.TranscodeStatus,
	}
}

func (s *Service) Create(ctx context.Context, userID, folderID, filePath, title, mimeType, hash string, size int64, width, height *int, capturedAt *int64, metadata *string, duration *int, transcodeStatus *string) (*MediaItem, bool, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, false, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	m := newMediaInsert(userID, folderID, filePath, title, mimeType, hash, size, width, height, capturedAt, metadata, duration, transcodeStatus)
	inserted, err := insertMedia(ctx, tdb, m)
	if err != nil {
		return nil, false, err
	}
	if !inserted {
		return nil, true, nil
	}
	return m.item(), false, nil
}

// CreateWithinQuota atomically checks the user's storage quota and inserts the
// media row in a single transaction. Concurrent uploads for the same user are
// serialized by a transaction-scoped advisory lock, so N parallel requests
// cannot all read the same "used" value and collectively blow past the limit.
// Returns ErrQuotaExceeded when the insert would exceed the limit, and
// (nil, true, nil) on hash conflict — same contract as Create.
func (s *Service) CreateWithinQuota(ctx context.Context, userID, folderID, filePath, title, mimeType, hash string, size int64, width, height *int, capturedAt *int64, metadata *string, duration *int, transcodeStatus *string) (*MediaItem, bool, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, false, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	tx, err := tdb.Begin(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("begin media txn: %w", err)
	}
	defer tx.Rollback()

	// Serialize check+insert per user. hashtext keeps the lock key bounded.
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", userID); err != nil {
		return nil, false, fmt.Errorf("quota lock: %w", err)
	}
	if err := checkStorageQuota(ctx, tx, userID, size); err != nil {
		return nil, false, err
	}

	m := newMediaInsert(userID, folderID, filePath, title, mimeType, hash, size, width, height, capturedAt, metadata, duration, transcodeStatus)
	inserted, err := insertMedia(ctx, tx, m)
	if err != nil {
		return nil, false, err
	}
	if !inserted {
		return nil, true, nil
	}
	if err := tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("commit media insert: %w", err)
	}
	return m.item(), false, nil
}

func checkStorageQuota(ctx context.Context, tx *sql.Tx, userID string, size int64) error {
	if size <= 0 {
		return nil
	}
	var limit sql.NullInt64
	if err := tx.QueryRow("SELECT storage_limit FROM users WHERE id = $1", userID).Scan(&limit); err != nil {
		return fmt.Errorf("query storage limit: %w", err)
	}
	if !limit.Valid || limit.Int64 < 0 {
		return nil
	}
	var used int64
	if err := tx.QueryRow("SELECT COALESCE(SUM(size), 0) FROM media WHERE user_id = $1", userID).Scan(&used); err != nil {
		return fmt.Errorf("query storage usage: %w", err)
	}
	if used+size > limit.Int64 {
		return ErrQuotaExceeded
	}
	return nil
}
