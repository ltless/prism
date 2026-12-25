package media

import (
	"context"
	"fmt"

	"github.com/ltless/prism/internal/ai"
)

// Similarity thresholds for image-to-image CLIP cosine. Near-duplicates sit
// around 0.95 (see service_duplicates.go); "similar" is broader, so keep an
// absolute floor and trim the long tail relative to the best hit.
const (
	similarMinScore     = 0.68
	similarTopMargin    = 0.25
	similarDefaultLimit = 24
	similarMaxLimit     = 60
)

type SimilarResponse struct {
	Items []MediaItem `json:"items"`
	Total int         `json:"total"`
}

// FindSimilar returns non-trash media ranked by cosine similarity to mediaID's
// stored CLIP embedding. It reads persisted embeddings only, so it works even
// when the AI runtime/models are not loaded (as long as items were indexed).
func (s *Service) FindSimilar(ctx context.Context, userID, mediaID string, includeVault bool, limit int) (*SimilarResponse, error) {
	if limit <= 0 {
		limit = similarDefaultLimit
	} else if limit > similarMaxLimit {
		limit = similarMaxLimit
	}
	empty := &SimilarResponse{Items: []MediaItem{}, Total: 0}
	if s == nil || s.semantic == nil {
		return empty, nil
	}
	finder, ok := s.semantic.(SimilarFinder)
	if !ok {
		return empty, nil
	}

	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	vaultClause := " AND m.is_vault = FALSE"
	if includeVault {
		vaultClause = ""
	}
	rows, err := tdb.Query(ctx,
		`SELECT m.id FROM media m
		 JOIN media_embeddings e ON e.media_id = m.id AND e.user_id = m.user_id
		 WHERE m.user_id = $1 AND m.is_trash = FALSE AND e.model = $2`+vaultClause,
		userID, ai.EmbeddingModel)
	if err != nil {
		return nil, fmt.Errorf("query similar candidates: %w", err)
	}
	var candidateIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan similar candidate: %w", err)
		}
		candidateIDs = append(candidateIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("similar candidate rows: %w", err)
	}
	rows.Close()
	if len(candidateIDs) == 0 {
		return empty, nil
	}

	hits, err := finder.RankSimilar(ctx, tdb, userID, mediaID, candidateIDs)
	if err != nil {
		return nil, fmt.Errorf("rank similar: %w", err)
	}
	if len(hits) == 0 {
		return empty, nil
	}

	cutoff := hits[0].Score - similarTopMargin
	if cutoff < similarMinScore {
		cutoff = similarMinScore
	}
	ids := make([]string, 0, limit)
	scores := make(map[string]float64, limit)
	for _, h := range hits {
		if h.Score < cutoff {
			break // hits are sorted descending
		}
		ids = append(ids, h.ID)
		scores[h.ID] = float64(h.Score)
		if len(ids) == limit {
			break
		}
	}
	if len(ids) == 0 {
		return empty, nil
	}

	items, err := fetchMediaByIDsOrdered(ctx, tdb, userID, ids)
	if err != nil {
		return nil, fmt.Errorf("fetch similar media: %w", err)
	}
	for i := range items {
		items[i].Similarity = scores[items[i].ID]
	}
	return &SimilarResponse{Items: items, Total: len(items)}, nil
}
