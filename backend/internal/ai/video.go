package ai

import (
	"context"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	mediaS "github.com/ltless/prism/internal/media"
)

const (
	// videoSampleFrames bounds per-video AI work: frames sampled evenly across
	// the clip are tagged and embedded, then merged into one vector/tag set.
	videoSampleFrames = 5
)

// processVideo decrypts the stored video once, samples frames with ffmpeg, and
// merges the per-frame RAM++ tags and CLIP embeddings into one result.
func (s *Service) processVideo(ctx context.Context, userID, filePath string, p *Pipeline) (*ImageResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	absPath, err := s.storedAbsPath(userID, filePath)
	if err != nil {
		return nil, err
	}
	dec, err := s.storage.OpenDecryptedTemp(absPath)
	if err != nil {
		return nil, fmt.Errorf("decrypt media: %w", err)
	}
	defer dec.Close()

	dir, err := os.MkdirTemp("", "prism-ai-frames-*")
	if err != nil {
		return nil, fmt.Errorf("create frame dir: %w", err)
	}
	defer os.RemoveAll(dir)

	frames, err := mediaS.ExtractVideoFrames(ctx, dec.Name(), dir, videoSampleFrames)
	if err != nil {
		return nil, fmt.Errorf("extract video frames: %w", err)
	}

	results := make([]*ImageResult, 0, len(frames))
	for _, framePath := range frames {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		img, err := decodeFrameAndRemove(framePath)
		if err != nil {
			log.Printf("[ai] skip video frame %s: %v", filepath.Base(framePath), err)
			continue
		}
		res, err := p.TagAndEmbedImage(img)
		if err != nil {
			return nil, err
		}
		results = append(results, res)
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("no decodable video frames")
	}
	return mergeFrameResults(results), nil
}

// decodeFrameAndRemove decodes one temp frame and shreds the plaintext file
// immediately afterwards, regardless of decode success.
func decodeFrameAndRemove(path string) (image.Image, error) {
	defer mediaS.ShredAndRemove(path)
	return DecodeImage(path)
}

// mergeFrameResults combines per-frame outputs into one item result:
// embeddings are averaged then L2-normalized, and tags keep the highest score
// seen across frames (deduplicated case-insensitively, sorted by score).
func mergeFrameResults(results []*ImageResult) *ImageResult {
	if len(results) == 0 {
		return &ImageResult{Tags: []Tag{}, Embedding: nil}
	}

	dims := 0
	for _, r := range results {
		if r != nil && len(r.Embedding) > dims {
			dims = len(r.Embedding)
		}
	}
	sum := make([]float32, dims)
	used := 0
	tagScores := make(map[string]float32)
	for _, r := range results {
		if r == nil {
			continue
		}
		if dims > 0 && len(r.Embedding) == dims {
			for i, v := range r.Embedding {
				sum[i] += v
			}
			used++
		}
		for _, t := range r.Tags {
			name := strings.ToLower(strings.TrimSpace(t.Name))
			if name == "" {
				continue
			}
			if score, ok := tagScores[name]; !ok || t.Score > score {
				tagScores[name] = t.Score
			}
		}
	}

	var emb []float32
	if dims > 0 && used > 0 {
		inv := 1 / float32(used)
		for i := range sum {
			sum[i] *= inv
		}
		NormalizeL2(sum)
		emb = sum
	}

	tags := make([]Tag, 0, len(tagScores))
	for name, score := range tagScores {
		tags = append(tags, Tag{Name: name, Score: score})
	}
	sort.SliceStable(tags, func(i, j int) bool {
		if tags[i].Score == tags[j].Score {
			return tags[i].Name < tags[j].Name
		}
		return tags[i].Score > tags[j].Score
	})
	return &ImageResult{Tags: tags, Embedding: emb}
}
