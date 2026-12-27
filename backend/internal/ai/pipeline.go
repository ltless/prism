package ai

import (
	"bufio"
	"fmt"
	"image"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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

func newEngine(cfg Config, wantDML bool) (*ort.Engine, string, error) {
	lib, err := cfg.RuntimeLibrary()
	if err != nil {
		return nil, "", err
	}
	engine, err := ort.NewEngine(ort.WithLibraryPath(lib))
	if err != nil {
		return nil, "", fmt.Errorf("load onnxruntime: %w", err)
	}

	useDML := false
	if wantDML {
		if engine.IsProviderAvailable(ort.ProviderDirectML) {
			devices, derr := engine.EpDevices()
			if derr == nil {
				for _, d := range devices {
					if d.Name == ort.ProviderDirectML {
						useDML = true
						break
					}
				}
			}
		}
	}
	provider := "CPU"
	if useDML {
		provider = "DirectML"
	}
	return engine, provider, nil
}

func shouldTryDML(cfg Config) bool {
	switch strings.ToLower(cfg.Provider) {
	case "cpu":
		return false
	case "directml", "dml":
		return true
	default:
		return true // auto; newEngine checks availability, CPU on Linux/macOS
	}
}

func (p *Pipeline) newSession(modelPath string, graphLevel ort.GraphOptimizationLevel) (*ort.Session, error) {
	opts, err := p.engine.NewSessionOptions()
	if err != nil {
		return nil, err
	}
	defer opts.Destroy()
	threads := 4
	if p.threads > 0 {
		threads = p.threads
	}
	_ = opts.SetIntraOpNumThreads(int32(threads))
	_ = opts.SetInterOpNumThreads(1)
	_ = opts.SetExecutionMode(ort.ExecutionModeSequential)
	if err := opts.SetGraphOptimizationLevel(graphLevel); err != nil {
		return nil, err
	}
	if p.provider == "DirectML" {
		if err := opts.EnableExecutionProvider(ort.ProviderDirectML, nil); err != nil {
			return nil, fmt.Errorf("enable DirectML: %w", err)
		}
	}
	sess, err := p.engine.NewSession(modelPath, opts)
	if err != nil {
		return nil, err
	}
	return sess, nil
}

// LoadWorker loads RAM++ (tagger) and CLIP vision (embedding).
func LoadWorker(cfg Config) (*Pipeline, error) {
	if !cfg.ModelsAvailable() {
		return nil, fmt.Errorf("AI models/runtime are not available")
	}
	DMLRequested := shouldTryDML(cfg)
	engine, provider, err := newEngine(cfg, DMLRequested)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(cfg.Provider, "directml") || strings.EqualFold(cfg.Provider, "dml") {
		if provider != "DirectML" {
			engine.Destroy()
			return nil, fmt.Errorf("directml provider requested but not available")
		}
	}
	p := &Pipeline{engine: engine, provider: provider, threads: cfg.Threads}

	fail := func(err error) (*Pipeline, error) {
		p.Close()
		return nil, err
	}

	tagger, err := p.newSession(filepath.Join(cfg.ModelsDir, "ram-plus", "ram_plus_int8.onnx"), ort.GraphOptimizationLevelAll)
	if err != nil {
		return fail(fmt.Errorf("load RAM++ model: %w", err))
	}
	p.tagger = tagger

	// DML's graph optimizer crashes on the quantized CLIP vision graph at
	// Extended/All; Basic works and is only needed for the GPU EP path.
	visionLevel := ort.GraphOptimizationLevelAll
	if provider == "DirectML" {
		visionLevel = ort.GraphOptimizationLevelBasic
	}
	vision, err := p.newSession(filepath.Join(cfg.ModelsDir, "clip", "vision_model_quantized.onnx"), visionLevel)
	if err != nil {
		return fail(fmt.Errorf("load CLIP vision model: %w", err))
	}
	p.vision = vision

	defs, err := loadTagDefs(cfg.ModelsDir)
	if err != nil {
		return fail(err)
	}
	if p.tagger.Inputs[0].DataType == 0 || len(defs) == 0 {
		return fail(fmt.Errorf("invalid RAM++ model metadata"))
	}
	p.tags = defs

	// Face models are optional: without them the worker still tags/embeds
	// media and the People feature simply stays empty.
	if cfg.FaceModelsAvailable() {
		faceLevel := ort.GraphOptimizationLevelAll
		if provider == "DirectML" {
			faceLevel = ort.GraphOptimizationLevelBasic
		}
		detector, derr := p.newSession(filepath.Join(cfg.ModelsDir, filepath.FromSlash(faceDetectorModelRel)), faceLevel)
		embedder, eerr := p.newSession(filepath.Join(cfg.ModelsDir, filepath.FromSlash(faceEmbedderModelRel)), faceLevel)
		if derr != nil || eerr != nil {
			if detector != nil {
				detector.Destroy()
			}
			if embedder != nil {
				embedder.Destroy()
			}
			if derr != nil {
				log.Printf("[ai] face detector unavailable: %v", derr)
			}
			if eerr != nil {
				log.Printf("[ai] face embedder unavailable: %v", eerr)
			}
		} else {
			p.faceDetector = detector
			p.faceEmbedder = embedder
		}
	}

	log.Printf("[ai] worker pipeline loaded (provider=%s, tags=%d, faces=%v)", provider, len(defs), p.FacesAvailable())
	return p, nil
}

// LoadSearch loads only the CLIP text encoder for semantic query embedding.
func LoadSearch(cfg Config) (*Pipeline, error) {
	if !cfg.ModelsAvailable() {
		return nil, fmt.Errorf("AI models/runtime are not available")
	}
	engine, provider, err := newEngine(cfg, shouldTryDML(cfg))
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(cfg.Provider, "directml") || strings.EqualFold(cfg.Provider, "dml") {
		if provider != "DirectML" {
			engine.Destroy()
			return nil, fmt.Errorf("directml provider requested but not available")
		}
	}
	p := &Pipeline{engine: engine, provider: provider, threads: cfg.Threads}
	fail := func(err error) (*Pipeline, error) {
		p.Close()
		return nil, err
	}
	tok, err := LoadTokenizer(filepath.Join(cfg.ModelsDir, "clip"))
	if err != nil {
		return fail(err)
	}
	p.tokenizer = tok
	text, err := p.newSession(filepath.Join(cfg.ModelsDir, "clip", "text_model_quantized.onnx"), ort.GraphOptimizationLevelAll)
	if err != nil {
		return fail(fmt.Errorf("load CLIP text model: %w", err))
	}
	p.text = text
	if p.text.Inputs[0].DataType == 0 {
		return fail(fmt.Errorf("invalid CLIP text model metadata"))
	}
	log.Printf("[ai] search pipeline loaded (provider=%s)", provider)
	return p, nil
}

// Close destroys sessions and unloads the ORT engine/DLL. Safe to call twice.
func (p *Pipeline) Close() {
	if p == nil {
		return
	}
	if p.tagger != nil {
		p.tagger.Destroy()
		p.tagger = nil
	}
	if p.vision != nil {
		p.vision.Destroy()
		p.vision = nil
	}
	if p.text != nil {
		p.text.Destroy()
		p.text = nil
	}
	if p.faceDetector != nil {
		p.faceDetector.Destroy()
		p.faceDetector = nil
	}
	if p.faceEmbedder != nil {
		p.faceEmbedder.Destroy()
		p.faceEmbedder = nil
	}
	if p.engine != nil {
		p.engine.Destroy()
		p.engine = nil
	}
}

func loadTagDefs(modelsDir string) ([]tagDef, error) {
	names, err := readLines(filepath.Join(modelsDir, "ram-plus", "ram_tag_list.txt"))
	if err != nil {
		return nil, fmt.Errorf("read RAM++ tag list: %w", err)
	}
	thresholds, err := readLines(filepath.Join(modelsDir, "ram-plus", "ram_tag_list_threshold.txt"))
	if err != nil {
		return nil, fmt.Errorf("read RAM++ thresholds: %w", err)
	}
	if len(names) != len(thresholds) || len(names) == 0 {
		return nil, fmt.Errorf("RAM++ tag/threshold count mismatch: %d vs %d", len(names), len(thresholds))
	}
	defs := make([]tagDef, len(names))
	for i, name := range names {
		t, err := strconv.ParseFloat(thresholds[i], 32)
		if err != nil {
			return nil, fmt.Errorf("parse RAM++ threshold line %d: %w", i+1, err)
		}
		defs[i] = tagDef{
			name:       name,
			threshold:  float32(t),
			categories: CategoriesForTag(name),
		}
	}
	return defs, nil
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines, sc.Err()
}

func (p *Pipeline) run(sess *ort.Session, inputName string, shape []int64, data any) ([]float32, error) {
	in, err := p.engine.NewTensor(shape, data)
	if err != nil {
		return nil, fmt.Errorf("create input tensor: %w", err)
	}
	defer in.Destroy()

	outputs, err := sess.Run(map[string]*ort.Value{inputName: in})
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, v := range outputs {
			v.Destroy()
		}
	}()
	out := outputs[sess.Outputs[0].Name]
	if out == nil {
		return nil, fmt.Errorf("missing output %q", sess.Outputs[0].Name)
	}
	raw, err := ort.GetTensorData[float32](out)
	if err != nil {
		return nil, err
	}
	// GetTensorData points into ORT-owned memory; copy before Destroy.
	res := make([]float32, len(raw))
	copy(res, raw)
	return res, nil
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
