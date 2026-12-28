package media

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ltless/prism/internal/db"
)

// idPlaceholders appends ids as SQL placeholders starting at startIdx ($startIdx, ...).
func idPlaceholders(ids []string, startIdx int) (placeholders []string, args []interface{}) {
	placeholders = make([]string, len(ids))
	args = make([]interface{}, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", startIdx+i)
		args[i] = id
	}
	return placeholders, args
}

func (s *Service) BulkMove(ctx context.Context, userID string, mediaIDs []string, folderID *string) error {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	placeholders, idArgs := idPlaceholders(mediaIDs, 4)
	args := append([]interface{}{folderID, time.Now().Unix(), userID}, idArgs...)
	query := fmt.Sprintf("UPDATE media SET folder_id = $1, updated_at = $2 WHERE user_id = $3 AND id IN (%s)", strings.Join(placeholders, ","))
	_, err = tdb.Exec(ctx, query, args...)
	return err
}

// bulkField is a boolean media column that BulkSetField may update. A closed
// type: values outside the constants below cannot be formed outside this
// package, so a column name can never arrive from user input.
type bulkField string

const (
	FieldFavorite bulkField = "is_favorite"
	FieldTrash    bulkField = "is_trash"
	FieldVault    bulkField = "is_vault"
)

func (s *Service) BulkSetField(ctx context.Context, userID string, mediaIDs []string, field bulkField, value bool) error {
	// The value becomes a SQL identifier, so it must be one of the constants.
	// The caller never supplies it from input; this is the last line of defense.
	if field != FieldFavorite && field != FieldTrash && field != FieldVault {
		return fmt.Errorf("invalid bulk field %q", string(field))
	}

	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()
	placeholders, idArgs := idPlaceholders(mediaIDs, 4)
	args := append([]interface{}{value, time.Now().Unix(), userID}, idArgs...)
	query := fmt.Sprintf("UPDATE media SET %s = $1, updated_at = $2 WHERE user_id = $3 AND id IN (%s)", string(field), strings.Join(placeholders, ","))
	_, err = tdb.Exec(ctx, query, args...)
	if err == nil && field == FieldVault {
		s.invalidateVaultCache(userID)
	}
	return err
}

type TrashedItem struct {
	ID       string `json:"id"`
	FilePath string `json:"file_path"`
}

// queryTrashedItems runs a SELECT returning (id, file_path) rows.
func queryTrashedItems(ctx context.Context, tdb *db.TenantDB, query string, args ...interface{}) ([]TrashedItem, error) {
	rows, err := tdb.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []TrashedItem
	for rows.Next() {
		var item TrashedItem
		if err := rows.Scan(&item.ID, &item.FilePath); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows: %w", err)
	}
	return items, nil
}

// deleteTrashedMedia removes media matching the given WHERE suffix, returning
// the deleted rows' file references.
func (s *Service) deleteTrashedMedia(ctx context.Context, userID, where string, extraArgs ...interface{}) ([]TrashedItem, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	args := append([]interface{}{userID}, extraArgs...)
	items, err := queryTrashedItems(ctx, tdb,
		"SELECT id, file_path FROM media WHERE user_id = $1 AND "+where, args...)
	if err != nil {
		return nil, fmt.Errorf("query media: %w", err)
	}
	if _, err := tdb.Exec(ctx, "DELETE FROM media WHERE user_id = $1 AND "+where, args...); err != nil {
		return nil, fmt.Errorf("delete media: %w", err)
	}
	s.invalidateVaultCache(userID)
	return items, nil
}

func (s *Service) EmptyTrash(ctx context.Context, userID string) ([]TrashedItem, error) {
	return s.deleteTrashedMedia(ctx, userID, "is_trash = TRUE")
}

func (s *Service) ResolveDuplicate(ctx context.Context, userID, keepID string, deleteIDs []string) error {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	tx, err := tdb.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	// DELETE: WHERE user_id = $1 AND id IN ($2, $3, ...)
	placeholders, idArgs := idPlaceholders(deleteIDs, 2)
	deleteArgs := append([]interface{}{userID}, idArgs...)
	query := fmt.Sprintf("DELETE FROM media WHERE user_id = $1 AND id IN (%s)", strings.Join(placeholders, ","))
	if _, err := tx.Exec(query, deleteArgs...); err != nil {
		return fmt.Errorf("delete duplicates: %w", err)
	}

	if _, err := tx.Exec("UPDATE media SET updated_at = $3 WHERE user_id = $1 AND id = $2",
		userID, keepID, time.Now().Unix()); err != nil {
		return fmt.Errorf("update kept: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit duplicate resolution: %w", err)
	}
	s.invalidateVaultCache(userID)
	return nil
}

func (s *Service) DeleteAll(ctx context.Context, userID string) ([]TrashedItem, error) {
	return s.deleteTrashedMedia(ctx, userID, "TRUE")
}

func (s *Service) AutoCleanup(ctx context.Context, userID string, olderThan *int64) ([]TrashedItem, error) {
	if olderThan != nil && *olderThan > 0 {
		return s.deleteTrashedMedia(ctx, userID, "is_trash = TRUE AND (CASE WHEN updated_at < 100000000000 THEN updated_at * 1000 ELSE updated_at END) < $2", *olderThan)
	}
	return s.deleteTrashedMedia(ctx, userID, "is_trash = TRUE")
}
