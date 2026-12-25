package media

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/ltless/prism/internal/ai"
)

func TestHandler_Similar_NotFoundAndEmpty(t *testing.T) {
	e, h, token, _ := setupMediaHandler(t)
	e.GET("/api/v1/media/:id/similar", h.Similar)

	rec := testRequest(e, "GET", "/api/v1/media/nonexistent/similar", token, "", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing source, got %d: %s", rec.Code, rec.Body.String())
	}

	item, _, err := h.svc.Create(context.Background(), "test-user", "", "s.jpg", "S", "image/jpeg", "sim-h1", 10, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("create source: %v", err)
	}
	rec = testRequest(e, "GET", "/api/v1/media/"+item.ID+"/similar", token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp SimilarResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Total != 0 || resp.Items == nil || len(resp.Items) != 0 {
		t.Fatalf("expected empty similar response, got %+v", resp)
	}
}

func TestHandler_Similar_VaultLockedHidesSource(t *testing.T) {
	e, h, token, _ := setupMediaHandler(t)
	e.GET("/api/v1/media/:id/similar", h.Similar)

	item, _, err := h.svc.Create(context.Background(), "test-user", "", "v.jpg", "V", "image/jpeg", "sim-vault", 10, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("create source: %v", err)
	}
	if err := h.svc.Update(context.Background(), "test-user", item.ID, map[string]interface{}{"is_vault": true}); err != nil {
		t.Fatalf("vault source: %v", err)
	}

	rec := testRequest(e, "GET", "/api/v1/media/"+item.ID+"/similar", token, "", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected locked vault source to 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_Similar_ReturnsRankedItems(t *testing.T) {
	e, h, token, _ := setupMediaHandler(t)
	e.GET("/api/v1/media/:id/similar", h.Similar)
	ctx := context.Background()

	source, _, err := h.svc.Create(ctx, "test-user", "", "src.jpg", "Source", "image/jpeg", "sim-src-h", 10, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("create source: %v", err)
	}
	cand, _, err := h.svc.Create(ctx, "test-user", "", "cand.jpg", "Candidate", "image/jpeg", "sim-cand-h", 10, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	tdb, err := h.svc.pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	insertTestEmbedding(t, tdb, "test-user", source.ID, []float32{1, 0})
	insertTestEmbedding(t, tdb, "test-user", cand.ID, []float32{1, 0})

	h.svc.SetSemanticSearcher(&fakeSimilarFinder{hits: []ai.ScoredID{{ID: cand.ID, Score: 0.91}}})

	rec := testRequest(e, "GET", "/api/v1/media/"+source.ID+"/similar", token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp SimilarResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Total != 1 || len(resp.Items) != 1 || resp.Items[0].ID != cand.ID {
		t.Fatalf("unexpected similar response: %+v", resp)
	}
	if resp.Items[0].Similarity < 0.909 || resp.Items[0].Similarity > 0.911 {
		t.Fatalf("expected similarity 0.91, got %v", resp.Items[0].Similarity)
	}
}
