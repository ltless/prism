package media

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/ltless/prism/internal/db"
)

// MediaTag is one AI-generated tag attached to a media item.
type MediaTag struct {
	Tag      string  `json:"tag"`
	Score    float32 `json:"score"`
	Category string  `json:"category"`
}

type MediaItem struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	FilePath        string     `json:"filePath"`
	MimeType        string     `json:"mimeType"`
	Size            int64      `json:"size"`
	Width           *int       `json:"width"`
	Height          *int       `json:"height"`
	Hash            string     `json:"hash"`
	FolderID        *string    `json:"folderId"`
	IsFavorite      bool       `json:"isFavorite"`
	IsTrash         bool       `json:"isTrash"`
	IsVault         bool       `json:"isVault"`
	CapturedAt      *int64     `json:"capturedAt"`
	UpdatedAt       *int64     `json:"updatedAt"`
	CreatedAt       *int64     `json:"createdAt"`
	Metadata        *string    `json:"metadata"`
	Duration        *int       `json:"duration"`
	TranscodeStatus *string    `json:"transcodeStatus"`
	Tags            []MediaTag `json:"tags,omitempty"`
	// Similarity is only populated by FindSimilar (cosine score vs the source).
	Similarity float64 `json:"similarity,omitempty"`
}

type ListResponse struct {
	Items      []MediaItem `json:"items"`
	Total      int         `json:"total"`
	NextCursor string      `json:"nextCursor,omitempty"`
}

// mediaSelectCols is the standard media column list shared by List/Get/Search
// and the duplicate/dashboard queries.
const mediaSelectCols = `id, title, file_path, mime_type, size, width, height, hash,
	folder_id, is_favorite, is_trash, is_vault, captured_at, updated_at, created_at,
	metadata, duration, transcode_status`

// scanMediaPageWithTotal runs a paged media SELECT carrying a COUNT(*) OVER()
// total column and drains it into items + total.
func scanMediaPageWithTotal(ctx context.Context, tdb *db.TenantDB, userID, query, totalCol string, args []interface{}) ([]MediaItem, int, error) {
	rows, err := tdb.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("query media: %w", err)
	}
	defer rows.Close()

	var items []MediaItem
	var total int
	for rows.Next() {
		item, t, err := scanMediaItemWithTotal(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan media: %w", err)
		}
		total = t
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("rows iteration: %w", err)
	}
	if err := attachTags(ctx, tdb, userID, items); err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []MediaItem{}
	}
	return items, total, nil
}

// maxListTags is how many of an item's highest-confidence tags ride along in
// list/search/dashboard responses. The full set stays in media_tags.
const maxListTags = 10

// attachTags batches one query for all items on the page and fills each
// item's top tags by score.
func attachTags(ctx context.Context, tdb *db.TenantDB, userID string, items []MediaItem) error {
	if len(items) == 0 {
		return nil
	}
	byID := make(map[string][]int, len(items))
	for i := range items {
		byID[items[i].ID] = append(byID[items[i].ID], i)
	}
	args := make([]interface{}, 0, len(byID)+2)
	args = append(args, userID)
	placeholders := make([]string, 0, len(byID))
	idx := 2
	for id := range byID {
		placeholders = append(placeholders, fmt.Sprintf("$%d", idx))
		args = append(args, id)
		idx++
	}
	limitIdx := idx
	args = append(args, maxListTags)
	q := fmt.Sprintf(`SELECT media_id, tag, score, category FROM (
		SELECT mt.media_id, mt.tag, mt.score, mt.category,
			ROW_NUMBER() OVER (PARTITION BY mt.media_id ORDER BY mt.score DESC, mt.tag ASC) AS rn
		FROM media_tags mt
		WHERE mt.user_id = $1 AND mt.media_id IN (%s)
	) ranked WHERE rn <= $%d
	ORDER BY media_id, rn`, strings.Join(placeholders, ","), limitIdx)
	rows, err := tdb.Query(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("query media tags: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var mediaID string
		var t MediaTag
		if err := rows.Scan(&mediaID, &t.Tag, &t.Score, &t.Category); err != nil {
			return fmt.Errorf("scan media tag: %w", err)
		}
		for _, i := range byID[mediaID] {
			items[i].Tags = append(items[i].Tags, t)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("media tags rows: %w", err)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

// scanMediaItemDest builds the shared column destination list for a MediaItem
// plus a finalize closure that copies scanned nullable values into the struct.
// Returning destinations + finalizer lets row and row+total scanners share one
// column order and one assignment block.
func scanMediaItemDest(item *MediaItem) ([]any, func()) {
	var fav, trashBool, vaultBool bool
	var capturedAt, updatedAt, createdAt sql.NullInt64
	var meta, transcodeStatus sql.NullString
	var width, height, duration sql.NullInt64
	var folderID sql.NullString

	dest := []any{
		&item.ID, &item.Title, &item.FilePath, &item.MimeType, &item.Size,
		&width, &height, &item.Hash,
		&folderID, &fav, &trashBool, &vaultBool,
		&capturedAt, &updatedAt, &createdAt,
		&meta, &duration, &transcodeStatus,
	}
	finalize := func() {
		item.IsFavorite = fav
		item.IsTrash = trashBool
		item.IsVault = vaultBool
		if folderID.Valid {
			item.FolderID = &folderID.String
		}
		if capturedAt.Valid {
			item.CapturedAt = &capturedAt.Int64
		}
		if updatedAt.Valid {
			item.UpdatedAt = &updatedAt.Int64
		}
		if createdAt.Valid {
			item.CreatedAt = &createdAt.Int64
		}
		if meta.Valid {
			item.Metadata = &meta.String
		}
		if width.Valid {
			w := int(width.Int64)
			item.Width = &w
		}
		if height.Valid {
			h := int(height.Int64)
			item.Height = &h
		}
		if duration.Valid {
			d := int(duration.Int64)
			item.Duration = &d
		}
		if transcodeStatus.Valid {
			item.TranscodeStatus = &transcodeStatus.String
		}
	}
	return dest, finalize
}

func scanMediaItemRow(row rowScanner) (*MediaItem, error) {
	var item MediaItem
	dest, finalize := scanMediaItemDest(&item)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	finalize()
	return &item, nil
}

func scanMediaItem(rows *sql.Rows) (*MediaItem, error) {
	return scanMediaItemRow(rows)
}

// scanMediaItemWithTotal scans a row that carries an extra trailing COUNT(*)
// OVER() column — see List.
func scanMediaItemWithTotal(rows *sql.Rows) (*MediaItem, int, error) {
	var item MediaItem
	var total int
	dest, finalize := scanMediaItemDest(&item)
	dest = append(dest, &total)
	if err := rows.Scan(dest...); err != nil {
		return nil, 0, err
	}
	finalize()
	return &item, total, nil
}

// scanMediaRows runs a media SELECT and scans all rows into MediaItems.
func scanMediaRows(ctx context.Context, tdb *db.TenantDB, userID, q string, args []interface{}) ([]MediaItem, error) {
	rows, err := tdb.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query media: %w", err)
	}
	defer rows.Close()

	var items []MediaItem
	for rows.Next() {
		item, err := scanMediaItem(rows)
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows: %w", err)
	}
	if err := attachTags(ctx, tdb, userID, items); err != nil {
		return nil, err
	}
	if items == nil {
		items = []MediaItem{}
	}
	return items, nil
}
