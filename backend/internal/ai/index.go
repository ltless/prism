package ai

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/ltless/prism/internal/db"
)

// EmbeddingModel identifies the embedding space stored in media_embeddings.
// Bump/change this if the CLIP model is swapped so stale vectors are ignored.
const EmbeddingModel = "clip-vit-base-patch32"

// EmbeddingDimensions is the CLIP ViT-B/32 projection size.
const EmbeddingDimensions = 512

// ScoredID is one semantic search hit.
type ScoredID struct {
	ID    string
	Score float32
}

// embeddingIndex lazily loads each tenant's embeddings from Postgres into
// memory and keeps them in sync as the worker writes new vectors. Exact cosine
// over 100k x 512 float32 takes milliseconds in Go; no vector extension needed.
type embeddingIndex struct {
	mu    sync.Mutex
	users map[string]*userEmbeddings
}

type userEmbeddings struct {
	mu      sync.RWMutex
	loaded  bool
	vectors map[string][]float32
}

func newEmbeddingIndex() *embeddingIndex {
	return &embeddingIndex{users: make(map[string]*userEmbeddings)}
}

func (i *embeddingIndex) user(userID string) *userEmbeddings {
	i.mu.Lock()
	defer i.mu.Unlock()
	u := i.users[userID]
	if u == nil {
		u = &userEmbeddings{vectors: make(map[string][]float32)}
		i.users[userID] = u
	}
	return u
}

// ensureLoaded loads the tenant's vectors once. It returns the number of
// vectors now resident; 0 means no embeddings exist yet (caller falls back to
// keyword search).
func (u *userEmbeddings) ensureLoaded(ctx context.Context, tdb *db.TenantDB, userID string) (int, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.loaded {
		return len(u.vectors), nil
	}

	rows, err := tdb.Query(ctx,
		`SELECT media_id, embedding FROM media_embeddings WHERE user_id = $1 AND model = $2`,
		userID, EmbeddingModel)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	vectors := make(map[string][]float32)
	for rows.Next() {
		var mediaID string
		var raw []byte
		if err := rows.Scan(&mediaID, &raw); err != nil {
			return 0, err
		}
		vec, err := DecodeEmbedding(raw)
		if err != nil || len(vec) != EmbeddingDimensions {
			continue
		}
		vectors[mediaID] = vec
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	u.vectors = vectors
	u.loaded = true
	return len(vectors), nil
}

// upsert updates a resident cache entry after the worker commits a new
// embedding. If the tenant index was not loaded yet this is a no-op; the next
// search loads everything from Postgres.
func (u *userEmbeddings) upsert(mediaID string, vec []float32) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.loaded {
		return
	}
	cp := make([]float32, len(vec))
	copy(cp, vec)
	u.vectors[mediaID] = cp
}

// RankSemantic embeds query with CLIP text and scores candidateIDs against the
// tenant's in-memory embeddings. Returns nil, nil when there are no embeddings
// or candidates (caller falls back to keyword search).
func (s *Service) RankSemantic(ctx context.Context, tdb *db.TenantDB, userID, query string, candidateIDs []string) ([]ScoredID, error) {
	if s == nil || !s.Available() {
		return nil, ErrUnavailable
	}
	if strings.TrimSpace(query) == "" || len(candidateIDs) == 0 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	ui := s.index.user(userID)
	n, err := ui.ensureLoaded(ctx, tdb, userID)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}

	qv, err := s.EmbedQuery(ctx, query)
	if err != nil {
		return nil, err
	}

	hits := make([]ScoredID, 0, len(candidateIDs))
	ui.mu.RLock()
	for _, id := range candidateIDs {
		if vec, ok := ui.vectors[id]; ok && len(vec) == len(qv) {
			hits = append(hits, ScoredID{ID: id, Score: Cosine(qv, vec)})
		}
	}
	ui.mu.RUnlock()

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score == hits[j].Score {
			return hits[i].ID < hits[j].ID
		}
		return hits[i].Score > hits[j].Score
	})
	return hits, nil
}

// RankSimilar scores candidateIDs against the stored embedding for mediaID.
// Unlike RankSemantic it needs no model runtime: persisted vectors are enough,
// so similar-photo lookups keep working when the AI assets are offline.
// Returns nil, nil when the source or tenant has no embedding.
func (s *Service) RankSimilar(ctx context.Context, tdb *db.TenantDB, userID, mediaID string, candidateIDs []string) ([]ScoredID, error) {
	if s == nil || len(candidateIDs) == 0 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	ui := s.index.user(userID)
	n, err := ui.ensureLoaded(ctx, tdb, userID)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}

	ui.mu.RLock()
	src, ok := ui.vectors[mediaID]
	if !ok || len(src) == 0 {
		ui.mu.RUnlock()
		return nil, nil
	}
	hits := make([]ScoredID, 0, len(candidateIDs))
	for _, id := range candidateIDs {
		if id == mediaID {
			continue
		}
		vec, ok := ui.vectors[id]
		if !ok || len(vec) != len(src) {
			continue
		}
		hits = append(hits, ScoredID{ID: id, Score: Cosine(src, vec)})
	}
	ui.mu.RUnlock()

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score == hits[j].Score {
			return hits[i].ID < hits[j].ID
		}
		return hits[i].Score > hits[j].Score
	})
	return hits, nil
}
