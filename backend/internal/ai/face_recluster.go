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
	peopleOrder, meta, err := loadReclusterPeople(ctx, tx, userID)
	if err != nil {
		return err
	}
	faces, err := loadReclusterFaces(ctx, tx, userID)
	if err != nil {
		return err
	}
	if len(faces) == 0 {
		return nil
	}

	clusters, preserved, affected := seedManualClusters(peopleOrder, faces)
	if _, err := tx.ExecContext(ctx,
		`UPDATE media_faces SET person_id = NULL
		 WHERE user_id = $1 AND manual = FALSE AND octet_length(embedding) = $2`,
		userID, faceEmbeddingDimensions*4); err != nil {
		return fmt.Errorf("detach faces for recluster: %w", err)
	}

	assignments, err := assignReclusterFaces(ctx, tx, userID, faces, &clusters, now)
	if err != nil {
		return err
	}
	for _, c := range clusters {
		affected[c.id] = struct{}{}
	}
	if err := carryReclusterNames(ctx, tx, userID, peopleOrder, meta, clusters, faces, preserved, assignments, now); err != nil {
		return err
	}
	return recomputePeople(ctx, tx, userID, affected, now)
}

func loadReclusterPeople(ctx context.Context, tx *sql.Tx, userID string) ([]reclusterPerson, map[string]reclusterPerson, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, name, created_at FROM people WHERE user_id = $1 ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("load recluster people: %w", err)
	}
	defer rows.Close()
	var order []reclusterPerson
	meta := make(map[string]reclusterPerson)
	for rows.Next() {
		var p reclusterPerson
		if err := rows.Scan(&p.id, &p.name, &p.createdAt); err != nil {
			return nil, nil, fmt.Errorf("scan recluster person: %w", err)
		}
		order = append(order, p)
		meta[p.id] = p
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate recluster people: %w", err)
	}
	return order, meta, nil
}

func loadReclusterFaces(ctx context.Context, tx *sql.Tx, userID string) ([]reclusterFace, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT f.id, COALESCE(f.person_id, ''), f.manual, f.embedding
		 FROM media_faces f
		 JOIN media m ON m.id = f.media_id AND m.user_id = f.user_id
		 WHERE f.user_id = $1 AND octet_length(f.embedding) = $2
		 ORDER BY m.created_at ASC, f.created_at ASC, f.id ASC`,
		userID, faceEmbeddingDimensions*4)
	if err != nil {
		return nil, fmt.Errorf("load recluster faces: %w", err)
	}
	defer rows.Close()
	var faces []reclusterFace
	for rows.Next() {
		var f reclusterFace
		var raw []byte
		if err := rows.Scan(&f.id, &f.oldPersonID, &f.manual, &raw); err != nil {
			return nil, fmt.Errorf("scan recluster face: %w", err)
		}
		emb, err := DecodeEmbedding(raw)
		if err != nil || len(emb) != faceEmbeddingDimensions {
			continue
		}
		NormalizeL2(emb)
		f.embedding = emb
		faces = append(faces, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recluster faces: %w", err)
	}
	return faces, nil
}

// seedManualClusters builds the initial cluster list from manual faces and
// returns the set of person ids preserved by manual assignment plus the set of
// people touched by the recluster.
func seedManualClusters(peopleOrder []reclusterPerson, faces []reclusterFace) ([]faceCluster, map[string]struct{}, map[string]struct{}) {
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
	return clusters, preserved, affected
}

func assignReclusterFaces(ctx context.Context, tx *sql.Tx, userID string, faces []reclusterFace, clusters *[]faceCluster, now int64) (map[string]string, error) {
	assignments := make(map[string]string, len(faces))
	for _, f := range faces {
		if f.manual {
			if f.oldPersonID != "" {
				assignments[f.id] = f.oldPersonID
			}
			continue
		}
		var personID string
		if bestIdx := matchFaceCluster(*clusters, f.embedding); bestIdx >= 0 {
			mergeEmbeddingIntoCluster(&(*clusters)[bestIdx], f.embedding)
			personID = (*clusters)[bestIdx].id
		} else {
			personID = uuid.NewString()
			*clusters = append(*clusters, faceCluster{id: personID, centroid: f.embedding, count: 1})
			if err := insertPerson(ctx, tx, userID, personID, f.embedding, now); err != nil {
				return nil, err
			}
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE media_faces SET person_id = $3 WHERE user_id = $1 AND id = $2`,
			userID, f.id, personID); err != nil {
			return nil, fmt.Errorf("assign recluster face: %w", err)
		}
		assignments[f.id] = personID
	}
	return assignments, nil
}

// carryReclusterNames moves names from old people onto unnamed clusters with
// the largest shared face overlap so reclustering does not drop user labels
// needlessly.
func carryReclusterNames(ctx context.Context, tx *sql.Tx, userID string, peopleOrder []reclusterPerson, meta map[string]reclusterPerson, clusters []faceCluster, faces []reclusterFace, preserved map[string]struct{}, assignments map[string]string, now int64) error {
	oldOrder := make(map[string]int, len(peopleOrder))
	for i, p := range peopleOrder {
		oldOrder[p.id] = i
	}
	clusterName := make(map[string]string, len(clusters))
	clusterIDs := make(map[string]struct{}, len(clusters))
	for _, c := range clusters {
		clusterIDs[c.id] = struct{}{}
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
	return nil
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
