package media

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/ltless/prism/internal/ai"
)

var (
	ErrPersonNotFound    = errors.New("person not found")
	ErrFaceNotFound      = errors.New("face not found")
	ErrInvalidPersonName = errors.New("invalid person name")
)

const (
	maxPersonNameLen   = 80
	maxPersonMedia     = 200
	defaultPeoplePage  = 1
	defaultPeopleLimit = 60
	maxPeoplePageLimit = 200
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
	Items   []Person `json:"items"`
	Total   int      `json:"total"`
	Page    int      `json:"page"`
	Limit   int      `json:"limit"`
	HasMore bool     `json:"hasMore"`
}

type PersonDetail struct {
	Person
	Items   []MediaItem `json:"items"`
	Total   int         `json:"total"`
	Page    int         `json:"page"`
	Limit   int         `json:"limit"`
	HasMore bool        `json:"hasMore"`
}

func normalizePeoplePage(page, limit int) (int, int) {
	if page < 1 {
		page = defaultPeoplePage
	}
	if limit <= 0 {
		limit = defaultPeopleLimit
	}
	if limit > maxPeoplePageLimit {
		limit = maxPeoplePageLimit
	}
	return page, limit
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

// ListPeople returns all people clusters with at least one visible face. Trash
// is always excluded; vault faces are included only when the vault is unlocked.
func (s *Service) ListPeople(ctx context.Context, userID string, includeVault bool) (*PeopleResponse, error) {
	return s.listPeople(ctx, userID, includeVault, 0, 0)
}

// ListPeoplePaged returns one page of people ordered by photo count and name.
// Total is the number of matching people across all pages.
func (s *Service) ListPeoplePaged(ctx context.Context, userID string, includeVault bool, page, limit int) (*PeopleResponse, error) {
	page, limit = normalizePeoplePage(page, limit)
	return s.listPeople(ctx, userID, includeVault, page, limit)
}

func (s *Service) listPeople(ctx context.Context, userID string, includeVault bool, page, limit int) (*PeopleResponse, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	const baseWhere = `FROM people p
		JOIN media_faces f ON f.person_id = p.id AND f.user_id = p.user_id
		JOIN media m ON m.id = f.media_id AND m.user_id = f.user_id
		WHERE p.user_id = $1 AND m.is_trash = FALSE AND ($2 OR m.is_vault = FALSE)`

	var total int
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM (
			SELECT p.id `+baseWhere+`
			GROUP BY p.id
			HAVING COUNT(f.id) > 0
		) AS visible_people`, userID, includeVault).Scan(&total); err != nil {
		return nil, fmt.Errorf("count people: %w", err)
	}

	query := `SELECT p.id, p.name,
			COUNT(f.id)::int AS face_count,
			COUNT(DISTINCT f.media_id)::int AS photo_count,
			(ARRAY_AGG(f.id ORDER BY f.score DESC, f.created_at ASC))[1] AS cover_face_id
		` + baseWhere + `
		GROUP BY p.id, p.name, p.created_at
		HAVING COUNT(f.id) > 0
		ORDER BY COUNT(DISTINCT f.media_id) DESC, NULLIF(p.name, '') ASC NULLS LAST, p.created_at ASC, p.id ASC`
	if limit > 0 {
		offset := (page - 1) * limit
		query += fmt.Sprintf(" LIMIT %d OFFSET %d", limit, offset)
	}
	rows, err := tdb.Query(ctx, query, userID, includeVault)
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
	hasMore := false
	if limit > 0 {
		hasMore = (page-1)*limit+len(items) < total
	}
	return &PeopleResponse{Items: items, Total: total, Page: page, Limit: limit, HasMore: hasMore}, nil
}

// GetPerson returns one visible person and up to maxPersonMedia non-trash
// media items containing their face, in library order. Missing or locked
// vault-only people return ErrPersonNotFound.
func (s *Service) GetPerson(ctx context.Context, userID, personID string, includeVault bool) (*PersonDetail, error) {
	return s.getPerson(ctx, userID, personID, includeVault, 1, maxPersonMedia)
}

// GetPersonPaged returns one page of a person's visible photos. Total is the
// person's visible photo count across all pages.
func (s *Service) GetPersonPaged(ctx context.Context, userID, personID string, includeVault bool, page, limit int) (*PersonDetail, error) {
	page, limit = normalizePeoplePage(page, limit)
	return s.getPerson(ctx, userID, personID, includeVault, page, limit)
}

func (s *Service) getPerson(ctx context.Context, userID, personID string, includeVault bool, page, limit int) (*PersonDetail, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	detail := &PersonDetail{Items: []MediaItem{}, Page: page, Limit: limit}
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

	offset := 0
	if page > 1 {
		offset = (page - 1) * limit
	}
	q := fmt.Sprintf(`SELECT %s FROM media
		WHERE user_id = $1 AND is_trash = FALSE AND ($3 OR is_vault = FALSE)
		AND id IN (
			SELECT f.media_id FROM media_faces f
			WHERE f.user_id = $1 AND f.person_id = $2
		)
		ORDER BY created_at DESC, id DESC LIMIT %d OFFSET %d`, mediaSelectCols, limit, offset)
	items, err := scanMediaRows(ctx, tdb, userID, q, []interface{}{userID, personID, includeVault})
	if err != nil {
		return nil, err
	}
	detail.Items = items
	detail.Total = detail.PhotoCount
	detail.HasMore = offset+len(items) < detail.PhotoCount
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

// MergeCandidate is another visible person ranked by centroid similarity to
// the person being merged. Similarity is cosine similarity (higher = closer);
// ClusterMatch marks pairs inside the automatic clustering thresholds.
type MergeCandidate struct {
	Person
	Similarity   float64 `json:"similarity"`
	ClusterMatch bool    `json:"clusterMatch"`
}

// MergeCandidate thresholds mirror the conservative automatic clustering rules.
const (
	mergeStrongSimilarity = 0.55
	mergeClusterMargin    = 0.05
)

// MergeCandidates returns people similar to personID, most similar first.
// Locked vault media and trashed media are excluded unless includeVault is set.
func (s *Service) MergeCandidates(ctx context.Context, userID, personID string, includeVault bool, limit int) ([]MergeCandidate, error) {
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	var sourceCentroid []byte
	err = tdb.QueryRow(ctx,
		`SELECT centroid FROM people WHERE user_id = $1 AND id = $2`,
		userID, personID).Scan(&sourceCentroid)
	if err == sql.ErrNoRows {
		return nil, ErrPersonNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load person centroid: %w", err)
	}
	source, err := ai.DecodeEmbedding(sourceCentroid)
	if err != nil {
		return nil, fmt.Errorf("decode person centroid: %w", err)
	}

	if limit <= 0 || limit > maxPeoplePageLimit {
		limit = maxPeoplePageLimit
	}
	rows, err := tdb.Query(ctx, `SELECT p.id, p.name, p.centroid,
			COUNT(f.id)::int AS face_count,
			COUNT(DISTINCT f.media_id)::int AS photo_count,
			(ARRAY_AGG(f.id ORDER BY f.score DESC, f.created_at ASC))[1] AS cover_face_id
		FROM people p
		JOIN media_faces f ON f.person_id = p.id AND f.user_id = p.user_id
		JOIN media m ON m.id = f.media_id AND m.user_id = f.user_id
		WHERE p.user_id = $1 AND p.id <> $2 AND m.is_trash = FALSE AND ($3 OR m.is_vault = FALSE)
		GROUP BY p.id, p.name, p.centroid
		HAVING COUNT(f.id) > 0`, userID, personID, includeVault)
	if err != nil {
		return nil, fmt.Errorf("list merge candidates: %w", err)
	}
	defer rows.Close()

	candidates := []MergeCandidate{}
	for rows.Next() {
		var c MergeCandidate
		var name string
		var centroid []byte
		var cover sql.NullString
		if err := rows.Scan(&c.ID, &name, &centroid, &c.FaceCount, &c.PhotoCount, &cover); err != nil {
			return nil, fmt.Errorf("scan merge candidate: %w", err)
		}
		emb, derr := ai.DecodeEmbedding(centroid)
		if derr != nil || len(emb) != len(source) {
			continue
		}
		c.Name = name
		if cover.Valid {
			id := cover.String
			c.CoverFaceID = &id
		}
		c.Similarity = float64(ai.Cosine(source, emb))
		if c.Similarity >= mergeStrongSimilarity {
			c.ClusterMatch = true
		}
		candidates = append(candidates, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate merge candidates: %w", err)
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Similarity != candidates[j].Similarity {
			return candidates[i].Similarity > candidates[j].Similarity
		}
		if candidates[i].PhotoCount != candidates[j].PhotoCount {
			return candidates[i].PhotoCount > candidates[j].PhotoCount
		}
		return candidates[i].ID < candidates[j].ID
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	// Only flag a cluster match when there is a clear margin over the best
	// alternative, matching the clustering's ambiguity guard.
	if len(candidates) > 1 {
		best := candidates[0].Similarity
		second := candidates[1].Similarity
		if candidates[0].ClusterMatch && best-second < mergeClusterMargin {
			candidates[0].ClusterMatch = false
		}
	}
	return candidates, nil
}

// MovePersonMedia moves the faces this person has in one media item to another
// existing person, marking them manual so re-indexing keeps them there. The
// source person is removed when it has no faces left.
func (s *Service) MovePersonMedia(ctx context.Context, userID, sourceID, mediaID, targetID string) (bool, error) {
	if sourceID == "" || targetID == "" || mediaID == "" || sourceID == targetID {
		return false, ErrFaceNotFound
	}
	tdb, err := s.pool.Get(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("get tenant db: %w", err)
	}
	defer tdb.Close()

	tx, err := tdb.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin move person media: %w", err)
	}
	defer tx.Rollback()
	// Lock both people in a deterministic order so concurrent moves in
	// opposite directions cannot deadlock.
	firstID, secondID := sourceID, targetID
	if firstID > secondID {
		firstID, secondID = secondID, firstID
	}
	if err := lockPersonForUpdate(ctx, tx, userID, firstID); err != nil {
		return false, err
	}
	if err := lockPersonForUpdate(ctx, tx, userID, secondID); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE media_faces SET person_id = $4, manual = TRUE
		 WHERE user_id = $1 AND person_id = $2 AND media_id = $3`,
		userID, sourceID, mediaID, targetID)
	if err != nil {
		return false, fmt.Errorf("move faces to target person: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, ErrFaceNotFound
	}
	if err := ai.RecomputePeopleStats(ctx, tx, userID, []string{sourceID, targetID}); err != nil {
		return false, err
	}
	sourceDeleted, err := personMissing(ctx, tx, userID, sourceID)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit move person media: %w", err)
	}
	return sourceDeleted, nil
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
