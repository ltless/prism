package ai

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
)

type faceCluster struct {
	id       string
	centroid []float32
	count    int
}

type manualFaceOverride struct {
	boxX     float32
	boxY     float32
	boxW     float32
	boxH     float32
	personID string
	used     bool
}

// persistFaces replaces the stored faces for one media item and assigns each
// new face to an existing person cluster when cosine similarity to that
// person's centroid clears faceClusterSimilarity with a clear margin over the
// runner-up; otherwise it starts a new cluster. Faces carrying a manual
// split/remove override are matched back by bounding-box IoU and keep their
// manual assignment across re-indexing. Clusters touched by the replacement
// (including ones that become empty) have their centroid/face_count recomputed
// from persisted faces.
func persistFaces(ctx context.Context, tx *sql.Tx, userID, mediaID string, faces []Face, now int64) error {
	oldPersonIDs, err := facesPersonIDs(ctx, tx, userID, mediaID)
	if err != nil {
		return err
	}
	overrides, err := loadManualFaceOverrides(ctx, tx, userID, mediaID)
	if err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM media_faces WHERE user_id = $1 AND media_id = $2`, userID, mediaID); err != nil {
		return fmt.Errorf("clear media faces: %w", err)
	}

	clusters, err := loadFaceClusters(ctx, tx, userID)
	if err != nil {
		return err
	}

	touched := make(map[string]struct{}, len(oldPersonIDs)+len(faces))
	for _, id := range oldPersonIDs {
		touched[id] = struct{}{}
	}

	for _, face := range faces {
		if len(face.Embedding) == 0 {
			continue
		}
		emb := make([]float32, len(face.Embedding))
		copy(emb, face.Embedding)
		NormalizeL2(emb)

		manual := false
		var personID string

		if idx := matchManualOverride(face, overrides); idx >= 0 {
			manual = true
			ov := &overrides[idx]
			ov.used = true
			if ov.personID != "" {
				for i := range clusters {
					if clusters[i].id != ov.personID {
						continue
					}
					mergeEmbeddingIntoCluster(&clusters[i], emb)
					personID = clusters[i].id
					break
				}
			}
		} else if bestIdx := matchFaceCluster(clusters, emb); bestIdx >= 0 {
			mergeEmbeddingIntoCluster(&clusters[bestIdx], emb)
			personID = clusters[bestIdx].id
		} else {
			personID = uuid.NewString()
			clusters = append(clusters, faceCluster{id: personID, centroid: emb, count: 1})
			if err := insertPerson(ctx, tx, userID, personID, emb, now); err != nil {
				return err
			}
		}

		var personArg any
		if personID != "" {
			personArg = personID
			touched[personID] = struct{}{}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO media_faces (id, media_id, user_id, person_id, bbox_x, bbox_y, bbox_w, bbox_h, score, embedding, manual, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			uuid.NewString(), mediaID, userID, personArg,
			face.BoxX, face.BoxY, face.BoxW, face.BoxH, face.Score,
			EncodeEmbedding(emb), manual, now); err != nil {
			return fmt.Errorf("insert media face: %w", err)
		}
	}

	return recomputePeople(ctx, tx, userID, touched, now)
}

// insertPerson creates a new unnamed person cluster seeded with emb.
func insertPerson(ctx context.Context, tx *sql.Tx, userID, personID string, emb []float32, now int64) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO people (id, user_id, name, centroid, face_count, created_at, updated_at)
		 VALUES ($1, $2, '', $3, 0, $4, $4)`,
		personID, userID, EncodeEmbedding(emb), now); err != nil {
		return fmt.Errorf("insert person: %w", err)
	}
	return nil
}

// matchFaceCluster returns the best matching cluster index for emb, or -1
// when the face is below faceClusterSimilarity or too ambiguous (the best and
// runner-up centroids are within faceClusterMargin of each other).
func matchFaceCluster(clusters []faceCluster, emb []float32) int {
	bestIdx, secondIdx := -1, -1
	var bestScore, secondScore float32
	for i := range clusters {
		if len(clusters[i].centroid) != len(emb) || clusters[i].count <= 0 {
			continue
		}
		score := Cosine(clusters[i].centroid, emb)
		if bestIdx == -1 || score > bestScore {
			secondIdx, secondScore = bestIdx, bestScore
			bestIdx, bestScore = i, score
		} else if secondIdx == -1 || score > secondScore {
			secondIdx, secondScore = i, score
		}
	}
	if bestIdx < 0 || bestScore < faceClusterSimilarity {
		return -1
	}
	if secondIdx >= 0 && bestScore-secondScore < faceClusterMargin {
		return -1
	}
	return bestIdx
}

func mergeEmbeddingIntoCluster(c *faceCluster, emb []float32) {
	if c.count <= 0 || len(c.centroid) != len(emb) {
		cp := make([]float32, len(emb))
		copy(cp, emb)
		NormalizeL2(cp)
		c.centroid = cp
		c.count = 1
		return
	}
	weight := float32(c.count)
	sum := make([]float32, len(emb))
	for i := range emb {
		sum[i] = c.centroid[i]*weight + emb[i]
	}
	NormalizeL2(sum)
	c.centroid = sum
	c.count++
}

func matchManualOverride(face Face, overrides []manualFaceOverride) int {
	bestIdx := -1
	var bestScore float32
	for i := range overrides {
		if overrides[i].used {
			continue
		}
		score := normalizedBoxIOU(face.BoxX, face.BoxY, face.BoxW, face.BoxH,
			overrides[i].boxX, overrides[i].boxY, overrides[i].boxW, overrides[i].boxH)
		if score < faceManualMatchIOU {
			continue
		}
		if bestIdx == -1 || score > bestScore {
			bestIdx = i
			bestScore = score
		}
	}
	return bestIdx
}

func normalizedBoxIOU(ax, ay, aw, ah, bx, by, bw, bh float32) float32 {
	ix1 := max32(ax, bx)
	iy1 := max32(ay, by)
	ix2 := min32(ax+aw, bx+bw)
	iy2 := min32(ay+ah, by+bh)
	iw := ix2 - ix1
	ih := iy2 - iy1
	if iw <= 0 || ih <= 0 {
		return 0
	}
	inter := iw * ih
	union := aw*ah + bw*bh - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

func loadManualFaceOverrides(ctx context.Context, tx *sql.Tx, userID, mediaID string) ([]manualFaceOverride, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT COALESCE(person_id, ''), bbox_x, bbox_y, bbox_w, bbox_h
		 FROM media_faces
		 WHERE user_id = $1 AND media_id = $2 AND manual = TRUE`, userID, mediaID)
	if err != nil {
		return nil, fmt.Errorf("load manual face overrides: %w", err)
	}
	defer rows.Close()
	var out []manualFaceOverride
	for rows.Next() {
		var ov manualFaceOverride
		if err := rows.Scan(&ov.personID, &ov.boxX, &ov.boxY, &ov.boxW, &ov.boxH); err != nil {
			return nil, fmt.Errorf("scan manual face override: %w", err)
		}
		out = append(out, ov)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate manual face overrides: %w", err)
	}
	return out, nil
}

func facesPersonIDs(ctx context.Context, tx *sql.Tx, userID, mediaID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT DISTINCT person_id FROM media_faces
		 WHERE user_id = $1 AND media_id = $2 AND person_id IS NOT NULL`, userID, mediaID)
	if err != nil {
		return nil, fmt.Errorf("load old face person ids: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan old face person id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate old face person ids: %w", err)
	}
	return ids, nil
}

func loadFaceClusters(ctx context.Context, tx *sql.Tx, userID string) ([]faceCluster, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, centroid, face_count FROM people
		 WHERE user_id = $1 AND face_count > 0 ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, fmt.Errorf("load people clusters: %w", err)
	}
	defer rows.Close()
	var clusters []faceCluster
	for rows.Next() {
		var id string
		var raw []byte
		var count int
		if err := rows.Scan(&id, &raw, &count); err != nil {
			return nil, fmt.Errorf("scan person cluster: %w", err)
		}
		centroid, err := DecodeEmbedding(raw)
		if err != nil || len(centroid) == 0 {
			continue
		}
		clusters = append(clusters, faceCluster{id: id, centroid: centroid, count: count})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate people clusters: %w", err)
	}
	return clusters, nil
}
