package media

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/ltless/prism/internal/ai"
	"github.com/ltless/prism/internal/db"
)

// Semantic ranking limits. Quantized CLIP ViT-B/32 images share a common
// direction, so raw cosines sit in a narrow band (unrelated ~0.18-0.22, clear
// matches ~0.24-0.28). An absolute floor keeps noise out, while cutting off
// relative to the best hit keeps long libraries relevant; the cap bounds payloads.
const (
	semanticMinScore   = 0.22
	semanticTopMargin  = 0.03
	semanticMaxResults = 100
)

// listFilters captures the WHERE clauses and bind args for List. It is a
// straight extraction from List (F13) — no behavior change.
type listFilters struct {
	where []string
	args  []interface{}
}

// buildListWhere assembles List's filter set: tenant scope, folder,
// favorites, trash, vault and the escaped title search.
func buildListWhere(userID string, folderID *string, favorites, trash, vault bool, search string) listFilters {
	f := listFilters{
		where: []string{"user_id = $1"},
		args:  []interface{}{userID},
	}
	argIdx := 2

	if vault {
		f.where = append(f.where, "is_vault = TRUE")
	} else {
		f.where = append(f.where, "is_vault = FALSE")
	}
	if folderID != nil {
		f.where = append(f.where, fmt.Sprintf("folder_id = $%d", argIdx))
		f.args = append(f.args, *folderID)
		argIdx++
	}
	if favorites {
		f.where = append(f.where, "is_favorite = TRUE")
	}
	if trash {
		f.where = append(f.where, "is_trash = TRUE")
	} else {
		f.where = append(f.where, "is_trash = FALSE")
	}
	if search != "" {
		f.where = append(f.where, fmt.Sprintf("title ILIKE $%d ESCAPE '\\'", argIdx))
		escaped := strings.ReplaceAll(search, "%", "\\%")
		escaped = strings.ReplaceAll(escaped, "_", "\\_")
		f.args = append(f.args, "%"+escaped+"%")
	}
	return f
}

type SearchParams struct {
	Query    string   `json:"query"`
	FolderID *string  `json:"folder_id"`
	Tags     []string `json:"tags"`
	MimeType *string  `json:"mime_type"` // "image" or "video" — filters MIME LIKE 'type/%'
	DateFrom *int64   `json:"date_from"` // epoch ms
	DateTo   *int64   `json:"date_to"`   // epoch ms
	Page     int      `json:"page"`
	Limit    int      `json:"limit"`
	// IncludeVault allows vault items in results. Set by the handler only when
	// the caller holds a valid vault-unlock token; otherwise search would leak
	// vault items.
	IncludeVault bool
	// NameOnly restricts the text match to the file title. Off by default,
	// so a query also hits AI tags inside metadata.
	NameOnly bool
	// Sort orders keyword results (newest/oldest/title/largest/smallest).
	Sort string
	// DateField selects which timestamp the date range filters on:
	// "" / "captured" uses captured_at falling back to created_at; "uploaded"
	// uses created_at only.
	DateField string
}

// searchDateCol returns the ms-normalized timestamp expression for the date
// range filters. Upload and raw inserts disagree on seconds vs millis, so both
// columns are normalized before comparing against ms bounds.
func searchDateCol(field string) string {
	const createdMs = "(CASE WHEN created_at < 100000000000 THEN created_at * 1000 ELSE created_at END)"
	if field == "uploaded" {
		return createdMs
	}
	return "COALESCE(captured_at, " + createdMs + ")"
}

// buildSearchWhere assembles Search's filter set (F13 extraction): tenant
// scope, text search over title+metadata, folder, tags, mime and date range.
// The dedup subquery appends its own placeholders after the main args.
func buildSearchWhere(userID string, params SearchParams) listFilters {
	f := listFilters{
		where: []string{"user_id = $1", "is_trash = FALSE"},
		args:  []interface{}{userID},
	}
	if !params.IncludeVault {
		f.where = append(f.where, "is_vault = FALSE")
	}
	argIdx := 2

	// Text search. Name matches the title; describe also matches AI tags
	// stored in metadata and media_tags (keyword fallback when semantic
	// search is unavailable).
	if params.Query != "" {
		escaped := strings.ReplaceAll(params.Query, "%", "\\%")
		escaped = strings.ReplaceAll(escaped, "_", "\\_")
		qLike := "%" + strings.ToLower(escaped) + "%"
		clause := fmt.Sprintf(`LOWER(title) ILIKE $%d ESCAPE '\'`, argIdx)
		if !params.NameOnly {
			clause = fmt.Sprintf(`(LOWER(title) ILIKE $%[1]d ESCAPE '\'
				OR (metadata IS NOT NULL AND LOWER(metadata::text) LIKE $%[1]d ESCAPE '\')
				OR EXISTS (SELECT 1 FROM media_tags mt WHERE mt.media_id = media.id AND mt.user_id = $1 AND LOWER(mt.tag) LIKE $%[1]d ESCAPE '\'))`, argIdx)
		}
		f.where = append(f.where, clause)
		f.args = append(f.args, qLike)
		argIdx++
	}

	if params.FolderID != nil && *params.FolderID != "" {
		f.where = append(f.where, fmt.Sprintf("folder_id = $%d", argIdx))
		f.args = append(f.args, *params.FolderID)
		argIdx++
	}

	if len(params.Tags) > 0 {
		tagPlaceholders := make([]string, len(params.Tags))
		for i, tag := range params.Tags {
			tagPlaceholders[i] = fmt.Sprintf("$%d", argIdx)
			f.args = append(f.args, tag)
			argIdx++
		}
		f.where = append(f.where, fmt.Sprintf("id IN (SELECT media_id FROM media_tags WHERE user_id = $1 AND tag IN (%s))", strings.Join(tagPlaceholders, ",")))
	}

	// Mime type filter: "image" → mime_type LIKE 'image/%', "video" → LIKE 'video/%'.
	if params.MimeType != nil && *params.MimeType != "" {
		f.where = append(f.where, fmt.Sprintf("mime_type LIKE $%d", argIdx))
		f.args = append(f.args, *params.MimeType+"/%")
		argIdx++
	}

	// Date range on the chosen timestamp, normalized to epoch millis.
	dateCol := searchDateCol(params.DateField)
	if params.DateFrom != nil {
		f.where = append(f.where, fmt.Sprintf("%s >= $%d", dateCol, argIdx))
		f.args = append(f.args, *params.DateFrom)
		argIdx++
	}
	if params.DateTo != nil {
		f.where = append(f.where, fmt.Sprintf("%s <= $%d", dateCol, argIdx))
		f.args = append(f.args, *params.DateTo)
	}
	return f
}

// appendSearchDedup adds the one-row-per-hash dedup subquery to the Search
// filters. The subquery uses only the structural filters (no text/tags) so
// dedup stays consistent across queries; its placeholders start after the
// main-query args and reuse $1 (user_id) from buildSearchWhere.
func appendSearchDedup(f *listFilters, params SearchParams) {
	dateCol := searchDateCol(params.DateField)
	// user_id is already $1 in the main filters (buildSearchWhere) and shares
	// that bind arg; structural filters below start after the main args so no
	// post-hoc placeholder rewriting is needed.
	dedupBase := []string{"user_id = $1", "is_trash = FALSE"}
	var dedupArgs []interface{}
	nextIdx := len(f.args) + 1
	addFilter := func(template string, value interface{}) {
		dedupBase = append(dedupBase, fmt.Sprintf(template, nextIdx))
		dedupArgs = append(dedupArgs, value)
		nextIdx++
	}
	if !params.IncludeVault {
		dedupBase = append(dedupBase, "is_vault = FALSE")
	}
	if params.FolderID != nil && *params.FolderID != "" {
		addFilter("folder_id = $%d", *params.FolderID)
	}
	if params.MimeType != nil && *params.MimeType != "" {
		addFilter("mime_type LIKE $%d", *params.MimeType+"/%")
	}
	if params.DateFrom != nil {
		addFilter(dateCol+" >= $%d", *params.DateFrom)
	}
	if params.DateTo != nil {
		addFilter(dateCol+" <= $%d", *params.DateTo)
	}
	dedupQuery := fmt.Sprintf("SELECT MIN(id) FROM media WHERE %s GROUP BY hash", strings.Join(dedupBase, " AND "))
	f.args = append(f.args, dedupArgs...)
	f.where = append(f.where, "id IN ("+dedupQuery+")")
}

func (s *Service) Search(ctx context.Context, userID string, params SearchParams) (*ListResponse, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	// Clamp pagination the same way List does — Search without LIMIT returns
	// the whole library in one payload.
	if params.Limit <= 0 || params.Limit > 200 {
		params.Limit = 100
	}
	if params.Page < 1 {
		params.Page = 1
	}

	if resp, ok := s.searchSemantic(ctx, tdb, userID, params); ok {
		return resp, nil
	}

	f := buildSearchWhere(userID, params)
	appendSearchDedup(&f, params)
	whereClause := strings.Join(f.where, " AND ")

	var total int
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM media WHERE %s", whereClause)
	if err := tdb.QueryRow(ctx, countQuery, f.args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count search: %w", err)
	}

	query := fmt.Sprintf(`SELECT %s
		FROM media WHERE %s ORDER BY %s LIMIT %d OFFSET %d`,
		mediaSelectCols, whereClause, listOrderBy(params.Sort), params.Limit, (params.Page-1)*params.Limit)

	items, err := scanMediaRows(ctx, tdb, userID, query, f.args)
	if err != nil {
		return nil, fmt.Errorf("query search: %w", err)
	}
	return &ListResponse{Items: items, Total: total}, nil
}

// searchSemantic handles describe-mode queries with CLIP embeddings. It
// returns ok=false when AI is unavailable, there are no embeddings, or no
// candidate clears the similarity threshold, so Search falls back to keyword
// matching.
func (s *Service) searchSemantic(ctx context.Context, tdb *db.TenantDB, userID string, params SearchParams) (*ListResponse, bool) {
	if s.semantic == nil || !s.semantic.Available() || params.NameOnly || strings.TrimSpace(params.Query) == "" {
		return nil, false
	}

	// Structural filters only (folder/date/mime/tags/vault/trash/dedup).
	structParams := params
	structParams.Query = ""
	f := buildSearchWhere(userID, structParams)
	appendSearchDedup(&f, structParams)
	rows, err := tdb.Query(ctx,
		fmt.Sprintf("SELECT id FROM media WHERE %s", strings.Join(f.where, " AND ")), f.args...)
	if err != nil {
		log.Printf("semantic candidate query: %v", err)
		return nil, false
	}
	var candidateIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			log.Printf("semantic candidate scan: %v", err)
			return nil, false
		}
		candidateIDs = append(candidateIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		log.Printf("semantic candidate rows: %v", err)
		return nil, false
	}
	rows.Close()
	if len(candidateIDs) == 0 {
		return &ListResponse{Items: []MediaItem{}, Total: 0}, true
	}

	hits, err := s.semantic.RankSemantic(ctx, tdb, userID, params.Query, candidateIDs)
	if err != nil {
		log.Printf("semantic search failed, using keyword fallback: %v", err)
		return nil, false
	}
	if len(hits) == 0 {
		return nil, false
	}

	cutoff := hits[0].Score - semanticTopMargin
	if cutoff < semanticMinScore {
		cutoff = semanticMinScore
	}
	filtered := make([]ai.ScoredID, 0, len(hits))
	for _, h := range hits {
		if h.Score < cutoff {
			break // hits are sorted descending
		}
		filtered = append(filtered, h)
		if len(filtered) == semanticMaxResults {
			break
		}
	}
	if len(filtered) == 0 {
		return nil, false
	}

	total := len(filtered)
	start := (params.Page - 1) * params.Limit
	if start >= total {
		return &ListResponse{Items: []MediaItem{}, Total: total}, true
	}
	end := start + params.Limit
	if end > total {
		end = total
	}
	pageIDs := make([]string, 0, end-start)
	for _, h := range filtered[start:end] {
		pageIDs = append(pageIDs, h.ID)
	}
	items, err := fetchMediaByIDsOrdered(ctx, tdb, userID, pageIDs)
	if err != nil {
		log.Printf("semantic result fetch failed, using keyword fallback: %v", err)
		return nil, false
	}
	return &ListResponse{Items: items, Total: total}, true
}

func fetchMediaByIDsOrdered(ctx context.Context, tdb *db.TenantDB, userID string, ids []string) ([]MediaItem, error) {
	if len(ids) == 0 {
		return []MediaItem{}, nil
	}
	placeholders, idArgs := idPlaceholders(ids, 2)
	args := append([]interface{}{userID}, idArgs...)
	q := fmt.Sprintf(`SELECT %s FROM media WHERE user_id = $1 AND id IN (%s)`,
		mediaSelectCols, strings.Join(placeholders, ","))
	items, err := scanMediaRows(ctx, tdb, userID, q, args)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]MediaItem, len(items))
	for _, it := range items {
		byID[it.ID] = it
	}
	ordered := make([]MediaItem, 0, len(ids))
	for _, id := range ids {
		if it, ok := byID[id]; ok {
			ordered = append(ordered, it)
		}
	}
	return ordered, nil
}
