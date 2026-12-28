package ai

import (
	"fmt"
	"image"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/ltless/prism/internal/ort"
)

// Tag is one RAM++ prediction above its per-tag threshold.
type Tag struct {
	Name  string
	Score float32
}

// ImageResult is the combined tagging + embedding output for one image.
type ImageResult struct {
	Tags       []Tag
	Categories map[string]float32
	Embedding  []float32
}

type tagDef struct {
	name       string
	threshold  float32
	categories []string
}

// Pipeline owns the loaded ORT engine and the sessions for one role:
// worker (RAM++ + CLIP vision) or search (CLIP text).
type Pipeline struct {
	engine   *ort.Engine
	provider string
	threads  int
	mu       sync.Mutex

	tagger *ort.Session
	vision *ort.Session
	text   *ort.Session

	faceDetector *ort.Session
	faceEmbedder *ort.Session

	tags      []tagDef
	tokenizer *Tokenizer
}

func (p *Pipeline) run(sess *ort.Session, inputName string, shape []int64, data any) ([]float32, error) {
	outputs, err := p.runAll(sess, inputName, shape, data)
	if err != nil {
		return nil, err
	}
	out := outputs[sess.Outputs[0].Name]
	if out == nil {
		return nil, fmt.Errorf("missing output %q", sess.Outputs[0].Name)
	}
	return out, nil
}

// TagAndEmbedImage runs RAM++ tagging and CLIP vision embedding.
func (p *Pipeline) TagAndEmbedImage(img image.Image) (*ImageResult, error) {
	if img == nil {
		return nil, fmt.Errorf("nil image")
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	ramData := preprocessRAMSquash(img)
	logits, err := p.run(p.tagger, p.tagger.Inputs[0].Name, []int64{1, 3, 384, 384}, ramData)
	if err != nil {
		return nil, fmt.Errorf("RAM++ inference: %w", err)
	}
	if len(logits) != len(p.tags) {
		return nil, fmt.Errorf("RAM++ output size %d does not match tag list %d", len(logits), len(p.tags))
	}

	cats := make(map[string]float32)
	tags := make([]Tag, 0, 32)
	for i, logit := range logits {
		prob := sigmoid(logit)
		def := p.tags[i]
		if prob < def.threshold {
			continue
		}
		tags = append(tags, Tag{Name: def.name, Score: prob})
		for _, cat := range def.categories {
			if prob > cats[cat] {
				cats[cat] = prob
			}
		}
	}
	sort.SliceStable(tags, func(i, j int) bool { return tags[i].Score > tags[j].Score })

	clipData := preprocessCLIP(img)
	emb, err := p.run(p.vision, p.vision.Inputs[0].Name, []int64{1, 3, 224, 224}, clipData)
	if err != nil {
		return nil, fmt.Errorf("CLIP vision inference: %w", err)
	}
	if len(emb) == 0 {
		return nil, fmt.Errorf("empty CLIP image embedding")
	}
	NormalizeL2(emb)

	return &ImageResult{Tags: tags, Categories: cats, Embedding: emb}, nil
}

// EmbedText runs the CLIP text encoder and returns a normalized embedding.
func (p *Pipeline) EmbedText(text string) ([]float32, error) {
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("empty query")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tokenizer == nil || p.text == nil {
		return nil, fmt.Errorf("text encoder not loaded")
	}
	ids := p.tokenizer.Encode(text)
	emb, err := p.run(p.text, p.text.Inputs[0].Name, []int64{1, clipMaxLength}, ids)
	if err != nil {
		return nil, fmt.Errorf("CLIP text inference: %w", err)
	}
	if len(emb) == 0 {
		return nil, fmt.Errorf("empty CLIP text embedding")
	}
	NormalizeL2(emb)
	return emb, nil
}

func sigmoid(x float32) float32 {
	if x >= 0 {
		return float32(1 / (1 + math.Exp(float64(-x))))
	}
	e := math.Exp(float64(x))
	return float32(e / (1 + e))
}
