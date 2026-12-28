package media

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func (s *Service) List(ctx context.Context, userID string, folderID *string, favorites, trash, vault, dedup bool, search string, page, limit int) (*ListResponse, error) {
	return s.ListWithSort(ctx, userID, folderID, favorites, trash, vault, dedup, search, page, limit, "", "")
}

// ListWithSort is List with an explicit sort order (newest, oldest, title,
// largest, smallest, while "timeline" aliases capture-date ordering here).
// cursor, when non-empty and valid for sort, switches pagination to keyset
// mode and ignores page.
func (s *Service) ListWithSort(ctx context.Context, userID string, folderID *string, favorites, trash, vault, dedup bool, search string, page, limit int, sort, cursor string) (*ListResponse, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if page < 1 {
		page = 1
	}

	f := buildListWhere(userID, folderID, favorites, trash, vault, search)
	baseWhere := strings.Join(f.where, " AND ")
	baseArgs := f.args

	var cur *keysetCursor
	f.where, f.args, cur = applyCursorWhere(f.where, f.args, sort, cursor)
	whereClause := strings.Join(f.where, " AND ")

	offset := (page - 1) * limit
	if cur != nil {
		offset = 0
		// Keyset pages need the overall total, not the remaining-row count
		// from the window function, so COUNT runs against the base filter.
		var total int
		countFrom := "media WHERE " + baseWhere
		if dedup {
			countFrom = fmt.Sprintf(`media WHERE id IN (SELECT MIN(id) FROM media WHERE %s GROUP BY hash)`, baseWhere)
		}
		if err := tdb.QueryRow(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", countFrom), baseArgs...).Scan(&total); err != nil {
			return nil, fmt.Errorf("count media: %w", err)
		}
		from := "media WHERE " + whereClause
		if dedup {
			from = fmt.Sprintf(`media WHERE id IN (SELECT MIN(id) FROM media WHERE %s GROUP BY hash)`, whereClause)
		}
		query := fmt.Sprintf(`SELECT %s FROM %s ORDER BY %s LIMIT %d`,
			mediaSelectCols, from, listOrderBy(sort), limit)
		items, err := scanMediaRows(ctx, tdb, userID, query, f.args)
		if err != nil {
			return nil, err
		}
		return &ListResponse{Items: items, Total: total, NextCursor: nextCursor(sort, items, offset, total)}, nil
	}

	// Total is computed in the same query via a window function — one round
	// trip and one scan instead of a separate COUNT(*) query per request.
	// Clients that need deep pagination should follow nextCursor (keyset);
	// page remains for page-1 callers and backward compatibility.
	const totalCol = "__total"

	from := "media WHERE " + whereClause
	if dedup {
		from = fmt.Sprintf(`media WHERE id IN (SELECT MIN(id) FROM media WHERE %s GROUP BY hash)`, whereClause)
	}
	query := fmt.Sprintf(`SELECT %s, COUNT(*) OVER() AS %s FROM %s ORDER BY %s LIMIT %d OFFSET %d`,
		mediaSelectCols, totalCol, from, listOrderBy(sort), limit, offset)
	items, total, err := scanMediaPageWithTotal(ctx, tdb, userID, query, totalCol, f.args)
	if err != nil {
		return nil, err
	}
	return &ListResponse{Items: items, Total: total, NextCursor: nextCursor(sort, items, offset, total)}, nil
}

func (s *Service) Get(ctx context.Context, userID, id string) (*MediaItem, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	row := tdb.QueryRow(ctx, `SELECT `+mediaSelectCols+`
		FROM media WHERE user_id = $1 AND id = $2`, userID, id)

	item, err := scanMediaItemRow(row)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("media not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get media: %w", err)
	}
	one := []MediaItem{*item}
	if err := attachTags(ctx, tdb, userID, one); err != nil {
		return nil, err
	}
	*item = one[0]

	return item, nil
}

// sanitizeTitle trims surrounding whitespace and strips control characters.
// It deliberately does NOT HTML-escape: titles are rendered as text by React,
// which escapes them on render, so storing entities would double-escape
// titles like "Tom & Jerry" into a literal "Tom &amp; Jerry" on screen.
func sanitizeTitle(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

var allowedUpdateColumns = map[string]bool{
	"title":            true,
	"folder_id":        true,
	"is_favorite":      true,
	"is_trash":         true,
	"is_vault":         true,
	"metadata":         true,
	"width":            true,
	"height":           true,
	"captured_at":      true,
	"duration":         true,
	"transcode_status": true,
}

func (s *Service) SaveEditorOverwrite(ctx context.Context, userID, mediaID, filePath, hash string, width, height int, size int64, mimeType, metadata string) error {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()
	now := time.Now().Unix()
	_, err = tdb.Exec(ctx,
		`UPDATE media SET file_path = $1, hash = $2, width = $3, height = $4, size = $5, mime_type = $6, metadata = $7, updated_at = $8 WHERE user_id = $9 AND id = $10`,
		filePath, hash, width, height, size, mimeType, metadata, now, userID, mediaID,
	)
	if err == nil {
		// The file's hash changed, so any cached vault hash answer is stale.
		s.invalidateVaultCache(userID)
	}
	return err
}

// buildUpdateSet renders SET clauses for the caller-supplied columns that
// allowedUpdateColumns permits, plus updated_at as the final clause. Args are
// numbered from $1 in the order the columns were visited; matched reports how
// many columns survived the allowlist, so callers can treat zero as a no-op.
func buildUpdateSet(updates map[string]interface{}) (clauses []string, args []interface{}, matched int) {
	for k, v := range updates {
		if !allowedUpdateColumns[k] {
			continue
		}
		clauses = append(clauses, fmt.Sprintf("%s = $%d", k, len(args)+1))
		args = append(args, v)
		matched++
	}
	clauses = append(clauses, fmt.Sprintf("updated_at = $%d", len(args)+1))
	args = append(args, time.Now().Unix())
	return clauses, args, matched
}

// applyMediaUpdate runs the allowlisted UPDATE for one media row and
// invalidates the vault cache when visibility changed.
func (s *Service) applyMediaUpdate(ctx context.Context, tdb mediaExecer, userID, id string, updates map[string]interface{}, allowEmpty bool) error {
	setClauses, args, matched := buildUpdateSet(updates)
	if allowEmpty && matched == 0 {
		return nil
	}
	query := fmt.Sprintf("UPDATE media SET %s WHERE user_id = $%d AND id = $%d",
		strings.Join(setClauses, ", "), len(args)+1, len(args)+2)
	args = append(args, userID, id)
	if _, err := tdb.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	if _, vaultChanged := updates["is_vault"]; vaultChanged {
		s.invalidateVaultCache(userID)
	}
	return nil
}

func (s *Service) Update(ctx context.Context, userID, id string, updates map[string]interface{}) error {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()
	return s.applyMediaUpdate(ctx, tdb, userID, id, updates, false)
}

func (s *Service) Delete(ctx context.Context, userID, id string) (*MediaItem, error) {
	item, err := s.Get(ctx, userID, id)
	if err != nil {
		return nil, err
	}

	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	res, err := tdb.Exec(ctx, "DELETE FROM media WHERE user_id = $1 AND id = $2", userID, id)
	if err != nil {
		return nil, fmt.Errorf("delete media: %w", err)
	}
	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		return nil, fmt.Errorf("media not found")
	}
	s.invalidateVaultCache(userID)
	return item, nil
}

// HashExists reports whether a media row with the given hash already exists
// for the user. Used to skip redundant file writes on duplicate uploads.
func (s *Service) HashExists(ctx context.Context, userID, hash string) (bool, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()
	var existing string
	err = tdb.QueryRow(ctx, "SELECT id FROM media WHERE user_id = $1 AND hash = $2 LIMIT 1", userID, hash).Scan(&existing)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check hash: %w", err)
	}
	return true, nil
}

func (s *Service) UpdateByHash(ctx context.Context, userID, hash string, updates map[string]interface{}) error {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	var id string
	err = tdb.QueryRow(ctx, "SELECT id FROM media WHERE user_id = $1 AND hash = $2", userID, hash).Scan(&id)
	if err == sql.ErrNoRows {
		return fmt.Errorf("media not found for hash: %s", hash)
	}
	if err != nil {
		return fmt.Errorf("lookup hash: %w", err)
	}
	return s.applyMediaUpdate(ctx, tdb, userID, id, updates, true)
}
