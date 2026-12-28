package media

import (
	"context"
	"fmt"
	"github.com/ltless/prism/internal/db"
	"strings"
)

type DashboardResponse struct {
	Items        []MediaItem      `json:"items"`
	Total        int              `json:"total"`
	FolderCounts map[string]int   `json:"folderCounts"`
	Timeline     []TimelineBucket `json:"timeline,omitempty"`
	// NextCursor is the keyset position for the following page; empty when
	// this page reached the end.
	NextCursor string `json:"nextCursor,omitempty"`
}

// TimelineBucket is the number of deduped media items landing in one local
// year/month when ordered by capture time (falling back to upload time).
type TimelineBucket struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	Count int `json:"count"`
}

type DashboardParams struct {
	FolderID   *string
	IsFavorite bool
	Categories []string
	MinScore   float64
	Page       int
	Limit      int
	// AllFolders drops the folder filter so the timeline can span the whole
	// library instead of just the unfiled inbox.
	AllFolders bool
	// Sort switches the item order: newest, oldest, title, largest, smallest,
	// or "timeline" (effective capture time; also enables Timeline buckets).
	Sort string
	// SummaryOnly skips items and folder counts, returning only Timeline.
	SummaryOnly bool
	// Timezone is an IANA zone used to bucket Timeline; unknown zones fall
	// back to UTC.
	Timezone string
	// IncludeVault admits vault items. Set by the handler only when a valid
	// vault-unlock token is present; otherwise the dashboard would be a side
	// channel to enumerate vault media.
	IncludeVault bool
	// Cursor switches pagination to keyset mode (ignores Page) when it
	// matches Sort.
	Cursor string
}

// Timestamps in media rows are epoch seconds from the upload path and epoch
// milliseconds from the column defaults, so normalize both to ms before
// ordering or bucketing.
const timelineEffectiveMsSQL = `(CASE WHEN COALESCE(captured_at, created_at) < 100000000000 THEN COALESCE(captured_at, created_at) * 1000 ELSE COALESCE(captured_at, created_at) END)`

func (s *Service) GetDashboard(ctx context.Context, userID string, params DashboardParams) (*DashboardResponse, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	// Clamp pagination like List does — the dashboard used to SELECT the whole
	// library with no LIMIT on every login.
	if params.Limit <= 0 || params.Limit > 200 {
		params.Limit = 100
	}
	if params.Page < 1 {
		params.Page = 1
	}
	offset := (params.Page - 1) * params.Limit

	where := []string{"user_id = $1", "is_trash = FALSE"}
	args := []interface{}{userID}
	argIdx := 2
	if !params.IncludeVault {
		where = append(where, "is_vault = FALSE")
	}

	if !params.AllFolders && params.FolderID != nil && len(params.Categories) == 0 {
		if *params.FolderID == "" {
			where = append(where, "folder_id IS NULL")
		} else {
			where = append(where, fmt.Sprintf("folder_id = $%d", argIdx))
			args = append(args, *params.FolderID)
			argIdx++
		}
	}
	if params.IsFavorite {
		where = append(where, "is_favorite = TRUE")
	}

	if len(params.Categories) > 0 {
		catPlaceholders := make([]string, len(params.Categories))
		for i, cat := range params.Categories {
			catPlaceholders[i] = fmt.Sprintf("$%d", argIdx)
			args = append(args, cat)
			argIdx++
		}
		minScoreIdx := argIdx
		args = append(args, params.MinScore)

		// Inline the tag match as a subquery instead of materializing the ID
		// list in Go and re-inlining it as N placeholders: a broad
		// category/score match could pull tens of thousands of IDs into memory
		// and blow up the follow-up query text. IN (subquery) is
		// set-equivalent here (F9).
		where = append(where, fmt.Sprintf(`id IN (
			SELECT DISTINCT media_id FROM media_tags
			WHERE user_id = $1 AND category IN (%s) AND score >= $%d
		)`, strings.Join(catPlaceholders, ","), minScoreIdx))
	}

	timelineSort := normalizeSort(params.Sort) == SortTimeline
	var buckets []TimelineBucket
	if timelineSort {
		buckets, err = queryTimelineBuckets(ctx, tdb, where, args, params.Timezone)
		if err != nil {
			return nil, err
		}
	}
	if params.SummaryOnly {
		if buckets == nil {
			buckets = []TimelineBucket{}
		}
		return &DashboardResponse{Items: []MediaItem{}, FolderCounts: map[string]int{}, Timeline: buckets}, nil
	}

	baseWhere := append([]string(nil), where...)
	baseArgs := append([]interface{}(nil), args...)
	where, args, cur := applyCursorWhere(where, args, params.Sort, params.Cursor)
	if cur != nil {
		offset = 0
	}

	orderBy := listOrderBy(params.Sort)
	items, total, err := s.queryDedupedMedia(ctx, tdb, userID, where, args, baseWhere, baseArgs, params.Limit, offset, orderBy)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []MediaItem{}
	}

	// Compute folder counts
	folderCounts, err := computeFolderCounts(ctx, tdb, userID, params.IncludeVault)
	if err != nil {
		return nil, fmt.Errorf("folder counts: %w", err)
	}

	return &DashboardResponse{
		Items:        items,
		Total:        total,
		FolderCounts: folderCounts,
		Timeline:     buckets,
		NextCursor:   nextCursor(params.Sort, items, offset, total),
	}, nil
}

// queryDedupedMedia returns one row per hash — the earliest upload — for the
// dashboard view, ordered by orderBy on the deduped set.
func (s *Service) queryDedupedMedia(ctx context.Context, tdb *db.TenantDB, userID string, where []string, args []interface{}, baseWhere []string, baseArgs []interface{}, limit, offset int, orderBy string) ([]MediaItem, int, error) {
	whereClause := strings.Join(where, " AND ")

	// total counts the base filter so keyset pages still report the overall
	// size, not just the rows after the cursor.
	var total int
	if err := tdb.QueryRow(ctx,
		fmt.Sprintf("SELECT COUNT(DISTINCT hash) FROM media WHERE %s", strings.Join(baseWhere, " AND ")),
		baseArgs...,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count deduped media: %w", err)
	}

	q := fmt.Sprintf(`SELECT %s FROM (
		SELECT DISTINCT ON (hash) %s FROM media WHERE %s
		ORDER BY hash, created_at ASC, id ASC
	) AS deduped ORDER BY %s LIMIT %d OFFSET %d`,
		mediaSelectCols, mediaSelectCols, whereClause, orderBy, limit, offset)

	items, err := scanMediaRows(ctx, tdb, userID, q, args)
	return items, total, err
}

// queryTimelineBuckets aggregates deduped items into local year/month buckets
// for the quick-jump rail. PostgreSQL resolves the IANA zone so DST boundaries
// bucket the same way the browser does; an unknown zone falls back to UTC.
func queryTimelineBuckets(ctx context.Context, tdb *db.TenantDB, where []string, args []interface{}, timezone string) ([]TimelineBucket, error) {
	whereClause := strings.Join(where, " AND ")
	tzParam := len(args) + 1
	q := fmt.Sprintf(`WITH deduped AS (
		SELECT DISTINCT ON (hash) %s AS ts FROM media WHERE %s
		ORDER BY hash, created_at ASC, id ASC
	)
	SELECT EXTRACT(YEAR FROM to_timestamp(ts / 1000.0) AT TIME ZONE COALESCE((SELECT name FROM pg_timezone_names WHERE name = $%d), 'UTC'))::int,
		EXTRACT(MONTH FROM to_timestamp(ts / 1000.0) AT TIME ZONE COALESCE((SELECT name FROM pg_timezone_names WHERE name = $%d), 'UTC'))::int,
		COUNT(*)::int
	FROM deduped
	WHERE ts IS NOT NULL AND ts > 0
	GROUP BY 1, 2
	ORDER BY 1 DESC, 2 DESC`, timelineEffectiveMsSQL, whereClause, tzParam, tzParam)

	queryArgs := make([]interface{}, 0, len(args)+1)
	queryArgs = append(queryArgs, args...)
	queryArgs = append(queryArgs, timezone)
	rows, err := tdb.Query(ctx, q, queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("query timeline buckets: %w", err)
	}
	defer rows.Close()

	buckets := []TimelineBucket{}
	for rows.Next() {
		var b TimelineBucket
		if err := rows.Scan(&b.Year, &b.Month, &b.Count); err != nil {
			return nil, fmt.Errorf("scan timeline bucket: %w", err)
		}
		buckets = append(buckets, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("timeline buckets rows: %w", err)
	}
	return buckets, nil
}

func computeFolderCounts(ctx context.Context, tdb *db.TenantDB, userID string, includeVault bool) (map[string]int, error) {
	folderCounts := map[string]int{}

	vaultClause := "AND m.is_vault = FALSE"
	if includeVault {
		vaultClause = ""
	}

	rows, err := tdb.Query(ctx,
		`SELECT f.id, COUNT(DISTINCT m.id) FROM folders f
		LEFT JOIN media m ON m.folder_id = f.id AND m.is_trash = FALSE `+vaultClause+` AND m.user_id = $1
		WHERE f.user_id = $1
		GROUP BY f.id`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("query folder counts: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var folderID string
		var count int
		if err := rows.Scan(&folderID, &count); err == nil {
			folderCounts[folderID] = count
		}
	}

	// Inbox count (media with no folder, excluding smart-tagged items)
	var inbox int
	if err := tdb.QueryRow(ctx,
		`SELECT COUNT(DISTINCT hash) FROM media WHERE user_id = $1 AND is_trash = FALSE AND is_vault = FALSE AND folder_id IS NULL`,
		userID,
	).Scan(&inbox); err != nil {
		return nil, fmt.Errorf("count inbox media: %w", err)
	}
	folderCounts["__inbox__"] = inbox

	return folderCounts, nil
}
