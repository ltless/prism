package ai

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ltless/prism/internal/ort"
)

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

// newPipeline creates a Pipeline with its ORT engine. When DirectML was
// explicitly requested but is unavailable the engine is destroyed and an error
// returned.
func newPipeline(cfg Config) (*Pipeline, error) {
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
	return &Pipeline{engine: engine, provider: provider, threads: cfg.Threads}, nil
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
	p, err := newPipeline(cfg)
	if err != nil {
		return nil, err
	}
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
	if p.provider == "DirectML" {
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

	p.loadFaceSessions(cfg)

	log.Printf("[ai] worker pipeline loaded (provider=%s, tags=%d, faces=%v)", p.provider, len(defs), p.FacesAvailable())
	return p, nil
}

// loadFaceSessions loads the optional face models. Without them the worker
// still tags/embeds media and the People feature simply stays empty.
func (p *Pipeline) loadFaceSessions(cfg Config) {
	if !cfg.FaceModelsAvailable() {
		return
	}
	level := ort.GraphOptimizationLevelAll
	if p.provider == "DirectML" {
		level = ort.GraphOptimizationLevelBasic
	}
	detector, derr := p.newSession(filepath.Join(cfg.ModelsDir, filepath.FromSlash(faceDetectorModelRel)), level)
	embedder, eerr := p.newSession(filepath.Join(cfg.ModelsDir, filepath.FromSlash(faceEmbedderModelRel)), level)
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
		return
	}
	p.faceDetector = detector
	p.faceEmbedder = embedder
}

// LoadSearch loads only the CLIP text encoder for semantic query embedding.
func LoadSearch(cfg Config) (*Pipeline, error) {
	p, err := newPipeline(cfg)
	if err != nil {
		return nil, err
	}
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
	log.Printf("[ai] search pipeline loaded (provider=%s)", p.provider)
	return p, nil
}

// Close destroys sessions and unloads the ORT engine/DLL. Safe to call twice.
func (p *Pipeline) Close() {
	if p == nil {
		return
	}
	for _, sess := range []**ort.Session{&p.tagger, &p.vision, &p.text, &p.faceDetector, &p.faceEmbedder} {
		if *sess != nil {
			(*sess).Destroy()
			*sess = nil
		}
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
