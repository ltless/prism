package media

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/ltless/prism/internal/ai"
)

var (
	ErrPersonNotFound    = errors.New("person not found")
	ErrFaceNotFound      = errors.New("face not found")
	ErrInvalidPersonName = errors.New("invalid person name")
)

const (
	maxPersonNameLen = 80
	maxPersonMedia   = 200
)

// Person is one auto-clustered identity shown in the People view.
type Person struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	FaceCount   int     `json:"faceCount"`
	PhotoCount  int     `json:"photoCount"`
	CoverFaceID *string `json:"coverFaceId"`
}

type PeopleResponse struct {
	Items []Person `json:"items"`
	Total int      `json:"total"`
}

type PersonDetail struct {
	Person
	Items []MediaItem `json:"items"`
	Total int         `json:"total"`
}

// FaceCropRecord is the minimal join row needed to render a face avatar.
type FaceCropRecord struct {
	MediaID  string
	FilePath string
	BBoxX    float32
	BBoxY    float32
	BBoxW    float32
	BBoxH    float32
	IsVault  bool
}

// ListPeople returns people clusters with at least one visible face. Trash is
// always excluded; vault faces are included only when the vault is unlocked.
func (s *Service) ListPeople(ctx context.Context, userID string, includeVault bool) (*PeopleResponse, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	rows, err := tdb.Query(ctx, `SELECT p.id, p.name,
			COUNT(f.id)::int AS face_count,
			COUNT(DISTINCT f.media_id)::int AS photo_count,
			(ARRAY_AGG(f.id ORDER BY f.score DESC, f.created_at ASC))[1] AS cover_face_id
		FROM people p
		JOIN media_faces f ON f.person_id = p.id AND f.user_id = p.user_id
		JOIN media m ON m.id = f.media_id AND m.user_id = f.user_id
		WHERE p.user_id = $1 AND m.is_trash = FALSE AND ($2 OR m.is_vault = FALSE)
		GROUP BY p.id, p.name, p.created_at
		HAVING COUNT(f.id) > 0
		ORDER BY COUNT(DISTINCT f.media_id) DESC, NULLIF(p.name, '') ASC NULLS LAST, p.created_at ASC, p.id ASC`,
		userID, includeVault)
	if err != nil {
		return nil, fmt.Errorf("list people: %w", err)
	}
	defer rows.Close()

	items := []Person{}
	for rows.Next() {
		var p Person
		var name string
		var cover sql.NullString
		if err := rows.Scan(&p.ID, &name, &p.FaceCount, &p.PhotoCount, &cover); err != nil {
			return nil, fmt.Errorf("scan person: %w", err)
		}
		p.Name = name
		if cover.Valid {
			id := cover.String
			p.CoverFaceID = &id
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate people: %w", err)
	}
	return &PeopleResponse{Items: items, Total: len(items)}, nil
}

// GetPerson returns one visible person and up to maxPersonMedia non-trash
// media items containing their face, in library order. Missing or locked
// vault-only people return ErrPersonNotFound.
func (s *Service) GetPerson(ctx context.Context, userID, personID string, includeVault bool) (*PersonDetail, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	detail := &PersonDetail{Items: []MediaItem{}}
	var name string
	var cover sql.NullString
	err = tdb.QueryRow(ctx, `SELECT p.id, p.name,
			COUNT(f.id)::int AS face_count,
			COUNT(DISTINCT f.media_id)::int AS photo_count,
			(ARRAY_AGG(f.id ORDER BY f.score DESC, f.created_at ASC))[1] AS cover_face_id
		FROM people p
		JOIN media_faces f ON f.person_id = p.id AND f.user_id = p.user_id
		JOIN media m ON m.id = f.media_id AND m.user_id = f.user_id
		WHERE p.user_id = $1 AND p.id = $2 AND m.is_trash = FALSE AND ($3 OR m.is_vault = FALSE)
		GROUP BY p.id, p.name
		HAVING COUNT(f.id) > 0`,
		userID, personID, includeVault).Scan(
		&detail.ID, &name, &detail.FaceCount, &detail.PhotoCount, &cover)
	if err == sql.ErrNoRows {
		return nil, ErrPersonNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get person: %w", err)
	}
	detail.Name = name
	if cover.Valid {
		id := cover.String
		detail.CoverFaceID = &id
	}

	q := fmt.Sprintf(`SELECT %s FROM media
		WHERE user_id = $1 AND is_trash = FALSE AND ($3 OR is_vault = FALSE)
		AND id IN (
			SELECT f.media_id FROM media_faces f
			WHERE f.user_id = $1 AND f.person_id = $2
		)
		ORDER BY created_at DESC, id DESC LIMIT %d`, mediaSelectCols, maxPersonMedia)
	items, err := scanMediaRows(ctx, tdb, userID, q, []interface{}{userID, personID, includeVault})
	if err != nil {
		return nil, err
	}
	detail.Items = items
	detail.Total = detail.PhotoCount
	return detail, nil
}

// RenamePerson updates a person's display name. An empty name resets the label
// to unnamed; names are sanitized and capped at maxPersonNameLen runes.
func (s *Service) RenamePerson(ctx context.Context, userID, personID, name string) error {
	name = sanitizeTitle(name)
	if utf8.RuneCountInString(name) > maxPersonNameLen {
		return ErrInvalidPersonName
	}
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	res, err := tdb.Exec(ctx,
		`UPDATE people SET name = $3, updated_at = $4 WHERE user_id = $1 AND id = $2`,
		userID, personID, name, time.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("rename person: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPersonNotFound
	}
	return nil
}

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

	rows, err := tx.QueryContext(ctx,
		`SELECT id, name FROM people WHERE user_id = $1 AND id IN ($2, $3) FOR UPDATE`,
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
	if _, ok := names[sourceID]; !ok {
		return ErrPersonNotFound
	}
	targetName, ok := names[targetID]
	if !ok {
		return ErrPersonNotFound
	}
	if targetName == "" && names[sourceID] != "" {
		targetName = names[sourceID]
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

	var locked string
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM people WHERE user_id = $1 AND id = $2 FOR UPDATE`, userID, personID).Scan(&locked)
	if err == sql.ErrNoRows {
		return nil, ErrPersonNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lock person: %w", err)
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

	var locked string
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM people WHERE user_id = $1 AND id = $2 FOR UPDATE`, userID, personID).Scan(&locked)
	if err == sql.ErrNoRows {
		return false, ErrPersonNotFound
	}
	if err != nil {
		return false, fmt.Errorf("lock person: %w", err)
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

// GetFaceCropRecord loads the media reference and normalized bbox for a face
// avatar, hiding faces from trash and (unless unlocked) vault media.
func (s *Service) GetFaceCropRecord(ctx context.Context, userID, faceID string, includeVault bool) (*FaceCropRecord, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	var rec FaceCropRecord
	err = tdb.QueryRow(ctx, `SELECT f.media_id, m.file_path, f.bbox_x, f.bbox_y, f.bbox_w, f.bbox_h, m.is_vault
		FROM media_faces f
		JOIN media m ON m.id = f.media_id AND m.user_id = f.user_id
		WHERE f.user_id = $1 AND f.id = $2 AND m.is_trash = FALSE AND ($3 OR m.is_vault = FALSE)`,
		userID, faceID, includeVault).Scan(
		&rec.MediaID, &rec.FilePath, &rec.BBoxX, &rec.BBoxY, &rec.BBoxW, &rec.BBoxH, &rec.IsVault)
	if err == sql.ErrNoRows {
		return nil, ErrFaceNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get face crop record: %w", err)
	}
	return &rec, nil
}
