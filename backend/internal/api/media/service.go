package media

import (
	"context"
	"log"
	"sync"

	"github.com/ltless/prism/internal/ai"
	"github.com/ltless/prism/internal/api/config"
	"github.com/ltless/prism/internal/db"
	"github.com/ltless/prism/internal/vault"
)

// SemanticSearcher ranks structurally-filtered candidate IDs against a text
// query using the tenant's in-memory CLIP embeddings.
type SemanticSearcher interface {
	Available() bool
	RankSemantic(ctx context.Context, tdb *db.TenantDB, userID, query string, candidateIDs []string) ([]ai.ScoredID, error)
}

// SimilarFinder ranks candidates against one media item's stored embedding.
type SimilarFinder interface {
	RankSimilar(ctx context.Context, tdb *db.TenantDB, userID, mediaID string, candidateIDs []string) ([]ai.ScoredID, error)
}

// AIQueue accepts image and video jobs for background tagging/embedding.
type AIQueue interface {
	EnqueueMedia(ctx context.Context, userID, mediaID string) error
}

type Service struct {
	pool     *db.TenantPool
	checker  config.ActiveChecker
	globalDB *db.GlobalDB
	pinLock  *vault.PinLock

	semantic SemanticSearcher
	aiQueue  AIQueue

	vaultMu    sync.Mutex
	vaultCache map[string]vaultHashCacheEntry
}

func NewService(pool *db.TenantPool, checker config.ActiveChecker) *Service {
	return &Service{pool: pool, checker: checker}
}

func (s *Service) SetGlobalDB(g *db.GlobalDB) {
	s.globalDB = g
	s.pinLock = vault.NewPinLock(g.DB)
}

func (s *Service) SetSemanticSearcher(searcher SemanticSearcher) {
	s.semantic = searcher
}

func (s *Service) SetAIQueue(queue AIQueue) {
	s.aiQueue = queue
}

// EnqueueAI schedules an image or video for background tagging/embedding.
// Failures are logged and never fail the upload/save request.
func (s *Service) EnqueueAI(ctx context.Context, userID, mediaID string) {
	if s == nil || s.aiQueue == nil {
		return
	}
	if err := s.aiQueue.EnqueueMedia(ctx, userID, mediaID); err != nil {
		log.Printf("enqueue ai job: %v", err)
	}
}

// AIStatus returns the user's AI indexing progress. When no AI service is
// wired it reports available=false.
func (s *Service) AIStatus(ctx context.Context, userID string) (*ai.Status, error) {
	if s == nil || s.semantic == nil {
		return &ai.Status{Available: false}, nil
	}
	statuser, ok := s.semantic.(interface {
		Status(context.Context, string) (*ai.Status, error)
	})
	if !ok {
		return &ai.Status{Available: s.semantic.Available()}, nil
	}
	return statuser.Status(ctx, userID)
}
