package ai

import (
	"context"
	"database/sql"
	"fmt"
	"image"
	"log"
	"strings"
	"time"

	"github.com/ltless/prism/internal/db"
)

func (s *Service) processJob(ctx context.Context, tdb *db.TenantDB, userID string, job claimedJob, p *Pipeline) error {
	var filePath, mimeType string
	err := tdb.QueryRow(ctx,
		`SELECT file_path, mime_type FROM media WHERE user_id = $1 AND id = $2`,
		userID, job.MediaID).Scan(&filePath, &mimeType)
	if err == sql.ErrNoRows {
		return fmt.Errorf("media row not found")
	}
	if err != nil {
		return fmt.Errorf("load media: %w", err)
	}
	var res *ImageResult
	var faces []Face
	// Persist faces only after a successful detection run: videos and failed
	// detection attempts must not wipe faces stored by an earlier indexing.
	facesRun := false
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		var img image.Image
		img, err = s.decodeStoredImage(userID, filePath)
		if err != nil {
			return err
		}
		res, faces, facesRun, err = analyzeImage(p, img, job)
		if err != nil {
			return err
		}
	case strings.HasPrefix(mimeType, "video/"):
		res, err = s.processVideo(ctx, userID, filePath, p)
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported mime type %q", mimeType)
	}

	now := time.Now().UnixMilli()
	tx, err := tdb.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin persist: %w", err)
	}
	defer tx.Rollback()

	if err := persistJobResult(ctx, tx, userID, job, res, faces, facesRun, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit job: %w", err)
	}

	s.index.user(userID).upsert(job.MediaID, res.Embedding)
	return nil
}

// analyzeImage runs tagging, CLIP embedding and optional best-effort face
// detection for one decoded image.
func analyzeImage(p *Pipeline, img image.Image, job claimedJob) (*ImageResult, []Face, bool, error) {
	res, err := p.TagAndEmbedImage(img)
	if err != nil {
		return nil, nil, false, err
	}
	if !p.FacesAvailable() {
		return res, nil, false, nil
	}
	// Face detection is optional best-effort: a bad frame/face crop
	// should not fail the tags/embedding job.
	faces, ferr := p.DetectFaces(img)
	if ferr != nil {
		log.Printf("[ai] job %d (media %s) face detection failed: %v", job.ID, job.MediaID, ferr)
		return res, nil, false, nil
	}
	return res, faces, true, nil
}

// persistJobResult writes tags, embedding, faces and the job's done status
// inside tx.
func persistJobResult(ctx context.Context, tx *sql.Tx, userID string, job claimedJob, res *ImageResult, faces []Face, facesRun bool, now int64) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM media_tags WHERE media_id = $1 AND user_id = $2`, job.MediaID, userID); err != nil {
		return fmt.Errorf("clear tags: %w", err)
	}
	if err := insertTags(ctx, tx, userID, job.MediaID, res.Tags); err != nil {
		return err
	}

	raw := EncodeEmbedding(res.Embedding)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO media_embeddings (media_id, user_id, model, dimensions, embedding, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (media_id) DO UPDATE
		 SET user_id = EXCLUDED.user_id, model = EXCLUDED.model,
		     dimensions = EXCLUDED.dimensions, embedding = EXCLUDED.embedding, updated_at = EXCLUDED.updated_at`,
		job.MediaID, userID, EmbeddingModel, len(res.Embedding), raw, now); err != nil {
		return fmt.Errorf("save embedding: %w", err)
	}

	if facesRun {
		if err := persistFaces(ctx, tx, userID, job.MediaID, faces, now); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE ai_jobs SET status = 'done', finished_at = $3, error = NULL WHERE id = $1 AND user_id = $2`,
		job.ID, userID, now); err != nil {
		return fmt.Errorf("mark job done: %w", err)
	}
	return nil
}

type execContexter interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertTags(ctx context.Context, tx execContexter, userID, mediaID string, tags []Tag) error {
	if len(tags) == 0 {
		return nil
	}
	if len(tags) > maxStoredTags {
		tags = tags[:maxStoredTags]
	}
	seen := make(map[string]struct{}, len(tags))
	placeholders := make([]string, 0, len(tags))
	args := make([]any, 0, 2+len(tags)*3)
	args = append(args, mediaID, userID)
	idx := 3
	for _, t := range tags {
		name := strings.ToLower(strings.TrimSpace(t.Name))
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		category := "general"
		if cats := CategoriesForTag(name); len(cats) > 0 {
			category = cats[0]
		}
		placeholders = append(placeholders, fmt.Sprintf("($1, $2, $%d, $%d, $%d)", idx, idx+1, idx+2))
		args = append(args, name, t.Score, category)
		idx += 3
	}
	if len(placeholders) == 0 {
		return nil
	}
	q := `INSERT INTO media_tags (media_id, user_id, tag, score, category) VALUES ` + strings.Join(placeholders, ", ")
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("insert tags: %w", err)
	}
	return nil
}
