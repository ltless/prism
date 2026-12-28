package media

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/ltless/prism/internal/ai"
)

// MergePeople folds sourceID into targetID: faces are reassigned, the target
// centroid/count are recomputed, and the source row is deleted. If the target
// is unnamed, the source's name carries over.
func (s *Service) MergePeople(ctx context.Context, userID, sourceID, targetID string) error {
	if sourceID == "" || targetID == "" || sourceID == targetID {
		return fmt.Errorf("invalid merge ids")
	}
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	tx, err := tdb.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin merge: %w", err)
	}
	defer tx.Rollback()

	// Lock both people in sorted id order to avoid opposite-direction merges
	// deadlocking on the two rows.
	firstID, secondID := sourceID, targetID
	if firstID > secondID {
		firstID, secondID = secondID, firstID
	}
	if err := lockPersonForUpdate(ctx, tx, userID, firstID); err != nil {
		return err
	}
	if err := lockPersonForUpdate(ctx, tx, userID, secondID); err != nil {
		return err
	}

	rows, err := tx.QueryContext(ctx,
		`SELECT id, name FROM people WHERE user_id = $1 AND id IN ($2, $3)`,
		userID, sourceID, targetID)
	if err != nil {
		return fmt.Errorf("lock people: %w", err)
	}
	names := make(map[string]string, 2)
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return fmt.Errorf("scan merge person: %w", err)
		}
		names[id] = name
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate merge people: %w", err)
	}
	rows.Close()
	sourceName, ok := names[sourceID]
	if !ok {
		return ErrPersonNotFound
	}
	targetName, ok := names[targetID]
	if !ok {
		return ErrPersonNotFound
	}
	if targetName == "" && sourceName != "" {
		targetName = sourceName
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE media_faces SET person_id = $3 WHERE user_id = $1 AND person_id = $2`,
		userID, sourceID, targetID); err != nil {
		return fmt.Errorf("reassign faces: %w", err)
	}
	if err := ai.RecomputePeopleStats(ctx, tx, userID, []string{targetID}); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE people SET name = $3 WHERE user_id = $1 AND id = $2`,
		userID, targetID, targetName); err != nil {
		return fmt.Errorf("update target person: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM people WHERE user_id = $1 AND id = $2`, userID, sourceID); err != nil {
		return fmt.Errorf("delete source person: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit merge: %w", err)
	}
	return nil
}

// DeletePerson removes a person cluster and detaches its faces (the faces
// stay stored without a person and can be re-clustered on a future re-index).
func (s *Service) DeletePerson(ctx context.Context, userID, personID string) error {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	tx, err := tdb.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete person: %w", err)
	}
	defer tx.Rollback()
	// Detach first: the composite FK cascades on person delete, so deleting
	// the person before unassigning would remove the face rows entirely.
	// Clear manual overrides so a future re-index may regroup these faces.
	if _, err := tx.ExecContext(ctx,
		`UPDATE media_faces SET person_id = NULL, manual = FALSE WHERE user_id = $1 AND person_id = $2`,
		userID, personID); err != nil {
		return fmt.Errorf("detach faces: %w", err)
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM people WHERE user_id = $1 AND id = $2`, userID, personID)
	if err != nil {
		return fmt.Errorf("delete person: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPersonNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete person: %w", err)
	}
	return nil
}

// ReclusterPeople rebuilds automatic people clusters from the stored face
// embeddings while preserving manual split/removed faces.
func (s *Service) ReclusterPeople(ctx context.Context, userID string) error {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	tx, err := tdb.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin recluster: %w", err)
	}
	defer tx.Rollback()
	if err := ai.ReclusterFaces(ctx, tx, userID, time.Now().UnixMilli()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit recluster: %w", err)
	}
	return nil
}

// SplitPersonMediaResult reports the new person created by a split and whether
// the source person became empty and was removed.
type SplitPersonMediaResult struct {
	PersonID      string
	SourceDeleted bool
}

// lockPersonForUpdate takes a row lock on a person, returning ErrPersonNotFound
// when it does not exist.
func lockPersonForUpdate(ctx context.Context, tx *sql.Tx, userID, personID string) error {
	var locked string
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM people WHERE user_id = $1 AND id = $2 FOR UPDATE`, userID, personID).Scan(&locked)
	if err == sql.ErrNoRows {
		return ErrPersonNotFound
	}
	if err != nil {
		return fmt.Errorf("lock person: %w", err)
	}
	return nil
}

// SplitPersonMedia moves the faces this person has in one media item into a
// new unnamed person and marks them manual so re-indexing keeps them apart.
func (s *Service) SplitPersonMedia(ctx context.Context, userID, personID, mediaID string) (*SplitPersonMediaResult, error) {
	if personID == "" || mediaID == "" {
		return nil, ErrFaceNotFound
	}
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	tx, err := tdb.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin split person: %w", err)
	}
	defer tx.Rollback()
	if err := lockPersonForUpdate(ctx, tx, userID, personID); err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx,
		`SELECT embedding FROM media_faces
		 WHERE user_id = $1 AND person_id = $2 AND media_id = $3 FOR UPDATE`,
		userID, personID, mediaID)
	if err != nil {
		return nil, fmt.Errorf("load faces to split: %w", err)
	}
	var sum []float32
	count := 0
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan face to split: %w", err)
		}
		emb, derr := ai.DecodeEmbedding(raw)
		if derr != nil {
			continue
		}
		if sum == nil {
			sum = make([]float32, len(emb))
		}
		if len(sum) != len(emb) {
			continue
		}
		for i := range emb {
			sum[i] += emb[i]
		}
		count++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate faces to split: %w", err)
	}
	rows.Close()
	if count == 0 {
		return nil, ErrFaceNotFound
	}
	ai.NormalizeL2(sum)

	newID := uuid.NewString()
	now := time.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO people (id, user_id, name, centroid, face_count, created_at, updated_at)
		 VALUES ($1, $2, '', $3, $4, $5, $5)`,
		newID, userID, ai.EncodeEmbedding(sum), count, now); err != nil {
		return nil, fmt.Errorf("insert split person: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE media_faces SET person_id = $4, manual = TRUE
		 WHERE user_id = $1 AND person_id = $2 AND media_id = $3`,
		userID, personID, mediaID, newID); err != nil {
		return nil, fmt.Errorf("move faces to split person: %w", err)
	}
	if err := ai.RecomputePeopleStats(ctx, tx, userID, []string{personID, newID}); err != nil {
		return nil, err
	}
	sourceDeleted, err := personMissing(ctx, tx, userID, personID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit split person: %w", err)
	}
	return &SplitPersonMediaResult{PersonID: newID, SourceDeleted: sourceDeleted}, nil
}

// RemovePersonMedia detaches the faces this person has in one media item and
// marks them manual so a future re-index does not group them back. Returns
// true when the person had no remaining faces and was removed.
func (s *Service) RemovePersonMedia(ctx context.Context, userID, personID, mediaID string) (bool, error) {
	if personID == "" || mediaID == "" {
		return false, ErrFaceNotFound
	}
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	tx, err := tdb.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin remove faces: %w", err)
	}
	defer tx.Rollback()
	if err := lockPersonForUpdate(ctx, tx, userID, personID); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE media_faces SET person_id = NULL, manual = TRUE
		 WHERE user_id = $1 AND person_id = $2 AND media_id = $3`,
		userID, personID, mediaID)
	if err != nil {
		return false, fmt.Errorf("detach faces from person: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, ErrFaceNotFound
	}
	if err := ai.RecomputePeopleStats(ctx, tx, userID, []string{personID}); err != nil {
		return false, err
	}
	sourceDeleted, err := personMissing(ctx, tx, userID, personID)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit remove faces: %w", err)
	}
	return sourceDeleted, nil
}

func personMissing(ctx context.Context, tx *sql.Tx, userID, personID string) (bool, error) {
	var n int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM people WHERE user_id = $1 AND id = $2`, userID, personID).Scan(&n); err != nil {
		return false, fmt.Errorf("check person existence: %w", err)
	}
	return n == 0, nil
}
