package ai

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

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
		} else {
			if bestIdx := matchFaceCluster(clusters, emb); bestIdx >= 0 {
				mergeEmbeddingIntoCluster(&clusters[bestIdx], emb)
				personID = clusters[bestIdx].id
			} else {
				personID = uuid.NewString()
				newCluster := faceCluster{id: personID, centroid: emb, count: 1}
				clusters = append(clusters, newCluster)
				if _, err := tx.ExecContext(ctx,
					`INSERT INTO people (id, user_id, name, centroid, face_count, created_at, updated_at)
					 VALUES ($1, $2, '', $3, 0, $4, $4)`,
					personID, userID, EncodeEmbedding(emb), now); err != nil {
					return fmt.Errorf("insert person: %w", err)
				}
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

	if err := recomputePeople(ctx, tx, userID, touched, now); err != nil {
		return err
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

type reclusterPerson struct {
	id        string
	name      string
	createdAt int64
}

type reclusterFace struct {
	id          string
	oldPersonID string
	manual      bool
	embedding   []float32
}

// ReclusterFaces rebuilds automatic people clusters for one user from the
// stored face embeddings without re-running detection. Manual faces (split or
// removed by the user) keep their person_id (or detached state) and seed their
// clusters; every non-manual face is reassigned with the current similarity
// threshold and ambiguity margin. Names follow clusters by maximum face
// overlap, and empty people are pruned. Faces with embeddings from an older
// recognizer (wrong dimensions) are left untouched.
func ReclusterFaces(ctx context.Context, tx *sql.Tx, userID string, now int64) error {
	peopleRows, err := tx.QueryContext(ctx,
		`SELECT id, name, created_at FROM people WHERE user_id = $1 ORDER BY created_at, id`, userID)
	if err != nil {
		return fmt.Errorf("load recluster people: %w", err)
	}
	var peopleOrder []reclusterPerson
	meta := make(map[string]reclusterPerson)
	for peopleRows.Next() {
		var p reclusterPerson
		if err := peopleRows.Scan(&p.id, &p.name, &p.createdAt); err != nil {
			peopleRows.Close()
			return fmt.Errorf("scan recluster person: %w", err)
		}
		peopleOrder = append(peopleOrder, p)
		meta[p.id] = p
	}
	if err := peopleRows.Err(); err != nil {
		peopleRows.Close()
		return fmt.Errorf("iterate recluster people: %w", err)
	}
	peopleRows.Close()

	faceRows, err := tx.QueryContext(ctx,
		`SELECT f.id, COALESCE(f.person_id, ''), f.manual, f.embedding
		 FROM media_faces f
		 JOIN media m ON m.id = f.media_id AND m.user_id = f.user_id
		 WHERE f.user_id = $1 AND octet_length(f.embedding) = $2
		 ORDER BY m.created_at ASC, f.created_at ASC, f.id ASC`,
		userID, faceEmbeddingDimensions*4)
	if err != nil {
		return fmt.Errorf("load recluster faces: %w", err)
	}
	var faces []reclusterFace
	for faceRows.Next() {
		var f reclusterFace
		var raw []byte
		if err := faceRows.Scan(&f.id, &f.oldPersonID, &f.manual, &raw); err != nil {
			faceRows.Close()
			return fmt.Errorf("scan recluster face: %w", err)
		}
		emb, err := DecodeEmbedding(raw)
		if err != nil || len(emb) != faceEmbeddingDimensions {
			continue
		}
		NormalizeL2(emb)
		f.embedding = emb
		faces = append(faces, f)
	}
	if err := faceRows.Err(); err != nil {
		faceRows.Close()
		return fmt.Errorf("iterate recluster faces: %w", err)
	}
	faceRows.Close()
	if len(faces) == 0 {
		return nil
	}

	// Manual faces stay put and seed their clusters.
	manualSums := make(map[string][]float32)
	manualCounts := make(map[string]int)
	affected := make(map[string]struct{})
	for _, f := range faces {
		if f.oldPersonID != "" {
			affected[f.oldPersonID] = struct{}{}
		}
		if !f.manual || f.oldPersonID == "" {
			continue
		}
		sum, ok := manualSums[f.oldPersonID]
		if !ok {
			sum = make([]float32, len(f.embedding))
			manualSums[f.oldPersonID] = sum
		}
		if len(sum) != len(f.embedding) {
			continue
		}
		for i := range f.embedding {
			sum[i] += f.embedding[i]
		}
		manualCounts[f.oldPersonID]++
	}

	preserved := make(map[string]struct{}, len(manualSums))
	clusters := make([]faceCluster, 0, len(manualSums))
	for _, p := range peopleOrder {
		count := manualCounts[p.id]
		if count == 0 {
			continue
		}
		centroid := manualSums[p.id]
		NormalizeL2(centroid)
		clusters = append(clusters, faceCluster{id: p.id, centroid: centroid, count: count})
		preserved[p.id] = struct{}{}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE media_faces SET person_id = NULL
		 WHERE user_id = $1 AND manual = FALSE AND octet_length(embedding) = $2`,
		userID, faceEmbeddingDimensions*4); err != nil {
		return fmt.Errorf("detach faces for recluster: %w", err)
	}

	assignments := make(map[string]string, len(faces))
	for _, f := range faces {
		if f.manual {
			if f.oldPersonID != "" {
				assignments[f.id] = f.oldPersonID
			}
			continue
		}
		var personID string
		if bestIdx := matchFaceCluster(clusters, f.embedding); bestIdx >= 0 {
			mergeEmbeddingIntoCluster(&clusters[bestIdx], f.embedding)
			personID = clusters[bestIdx].id
		} else {
			personID = uuid.NewString()
			clusters = append(clusters, faceCluster{id: personID, centroid: f.embedding, count: 1})
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO people (id, user_id, name, centroid, face_count, created_at, updated_at)
				 VALUES ($1, $2, '', $3, 0, $4, $4)`,
				personID, userID, EncodeEmbedding(f.embedding), now); err != nil {
				return fmt.Errorf("insert recluster person: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE media_faces SET person_id = $3 WHERE user_id = $1 AND id = $2`,
			userID, f.id, personID); err != nil {
			return fmt.Errorf("assign recluster face: %w", err)
		}
		assignments[f.id] = personID
	}

	// Carry names from old people onto unnamed clusters with the largest
	// shared face overlap so reclustering does not drop user labels needlessly.
	oldOrder := make(map[string]int, len(peopleOrder))
	for i, p := range peopleOrder {
		oldOrder[p.id] = i
	}
	clusterName := make(map[string]string, len(clusters))
	clusterIDs := make(map[string]struct{}, len(clusters))
	for _, c := range clusters {
		clusterIDs[c.id] = struct{}{}
		affected[c.id] = struct{}{}
		if p, ok := meta[c.id]; ok {
			clusterName[c.id] = p.name
		}
	}
	type overlapKey struct{ oldID, newID string }
	overlaps := make(map[overlapKey]int)
	for _, f := range faces {
		if f.manual || f.oldPersonID == "" {
			continue
		}
		if _, isPreserved := preserved[f.oldPersonID]; isPreserved {
			continue
		}
		newID := assignments[f.id]
		if newID == "" || newID == f.oldPersonID {
			continue
		}
		overlaps[overlapKey{f.oldPersonID, newID}]++
	}
	type nameCandidate struct {
		oldID, newID string
		overlap      int
		oldOrder     int
	}
	candidates := make([]nameCandidate, 0, len(overlaps))
	for k, n := range overlaps {
		if _, ok := meta[k.oldID]; !ok {
			continue
		}
		if _, ok := clusterIDs[k.newID]; !ok {
			continue
		}
		candidates = append(candidates, nameCandidate{
			oldID: k.oldID, newID: k.newID, overlap: n, oldOrder: oldOrder[k.oldID],
		})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].overlap != candidates[j].overlap {
			return candidates[i].overlap > candidates[j].overlap
		}
		if candidates[i].oldOrder != candidates[j].oldOrder {
			return candidates[i].oldOrder < candidates[j].oldOrder
		}
		if candidates[i].oldID != candidates[j].oldID {
			return candidates[i].oldID < candidates[j].oldID
		}
		return candidates[i].newID < candidates[j].newID
	})
	usedOld := make(map[string]struct{})
	usedNew := make(map[string]struct{})
	for _, c := range candidates {
		if _, ok := usedOld[c.oldID]; ok {
			continue
		}
		if _, ok := usedNew[c.newID]; ok {
			continue
		}
		if clusterName[c.newID] != "" || meta[c.oldID].name == "" {
			continue
		}
		usedOld[c.oldID] = struct{}{}
		usedNew[c.newID] = struct{}{}
		clusterName[c.newID] = meta[c.oldID].name
		if _, err := tx.ExecContext(ctx,
			`UPDATE people SET name = $3, updated_at = $4 WHERE user_id = $1 AND id = $2`,
			userID, c.newID, meta[c.oldID].name, now); err != nil {
			return fmt.Errorf("carry recluster name: %w", err)
		}
	}

	return recomputePeople(ctx, tx, userID, affected, now)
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

// RecomputePeopleStats recalculates centroid/face_count for the given people
// inside an existing transaction (used after merge/delete face reassignment).
func RecomputePeopleStats(ctx context.Context, tx *sql.Tx, userID string, ids []string) error {
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id != "" {
			set[id] = struct{}{}
		}
	}
	return recomputePeople(ctx, tx, userID, set, time.Now().UnixMilli())
}

// recomputePeople recalculates centroid and face_count for each person id from
// the persisted media_faces rows. People with no remaining faces are removed
// so hidden empty clusters don't linger after deletes/re-indexing.
func recomputePeople(ctx context.Context, tx *sql.Tx, userID string, ids map[string]struct{}, now int64) error {
	if len(ids) == 0 {
		return nil
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	sort.Strings(list)

	args := make([]any, 0, len(list)+1)
	args = append(args, userID)
	placeholders := make([]string, 0, len(list))
	for i, id := range list {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+2))
		args = append(args, id)
	}

	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT person_id, embedding FROM media_faces
		 WHERE user_id = $1 AND person_id IN (%s)`, strings.Join(placeholders, ",")), args...)
	if err != nil {
		return fmt.Errorf("load person faces: %w", err)
	}
	sums := make(map[string][]float32, len(list))
	counts := make(map[string]int, len(list))
	for rows.Next() {
		var personID string
		var raw []byte
		if err := rows.Scan(&personID, &raw); err != nil {
			rows.Close()
			return fmt.Errorf("scan person face: %w", err)
		}
		emb, err := DecodeEmbedding(raw)
		if err != nil {
			continue
		}
		sum, ok := sums[personID]
		if !ok {
			sum = make([]float32, len(emb))
			sums[personID] = sum
		}
		if len(sum) != len(emb) {
			continue
		}
		for i := range emb {
			sum[i] += emb[i]
		}
		counts[personID]++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate person faces: %w", err)
	}
	rows.Close()

	for _, id := range list {
		count := counts[id]
		if count == 0 {
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM people WHERE user_id = $1 AND id = $2`, userID, id); err != nil {
				return fmt.Errorf("delete empty person: %w", err)
			}
			continue
		}
		centroid := sums[id]
		NormalizeL2(centroid)
		if _, err := tx.ExecContext(ctx,
			`UPDATE people SET centroid = $3, face_count = $4, updated_at = $5
			 WHERE user_id = $1 AND id = $2`,
			userID, id, EncodeEmbedding(centroid), count, now); err != nil {
			return fmt.Errorf("update person stats: %w", err)
		}
	}
	return nil
}
