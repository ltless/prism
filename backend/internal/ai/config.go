package ai

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Config controls where the bundled AI runtime/models live and how they run.
type Config struct {
	ModelsDir  string
	RuntimeDir string
	// Provider is "auto", "cpu" or "directml". Auto prefers DirectML on
	// Windows when available and falls back to CPU.
	Provider string
	Threads  int
}

// DefaultConfig resolves the bundled models/ and runtime/ai directories by
// walking up from the working directory (backend/ -> repo root).
func DefaultConfig() Config {
	cfg := Config{
		Provider: getenvDefault("AI_PROVIDER", "auto"),
		Threads:  4,
	}
	if v := os.Getenv("AI_THREADS"); v != "" {
		if n, err := parseInt(v); err == nil && n > 0 {
			cfg.Threads = n
		}
	}
	if v := os.Getenv("AI_MODELS_PATH"); v != "" {
		cfg.ModelsDir = v
	} else if dir, ok := findUp("models"); ok {
		cfg.ModelsDir = dir
	}
	if v := os.Getenv("AI_RUNTIME_PATH"); v != "" {
		cfg.RuntimeDir = v
	} else if dir, ok := findUp("runtime", "ai"); ok {
		cfg.RuntimeDir = dir
	}
	return cfg
}

func findUp(parts ...string) (string, bool) {
	dir, err := os.Getwd()
	if err != nil {
		return "", false
	}
	for i := 0; i < 6; i++ {
		candidate := filepath.Join(append([]string{dir}, parts...)...)
		if _, err := os.Stat(candidate); err == nil {
			return candidate, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", false
}

func getenvDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseInt(s string) (int, error) {
	var n int
	_, err := fmt.Sscanf(s, "%d", &n)
	return n, err
}

// RuntimeLibrary returns the bundled onnxruntime shared library for the
// current OS/arch directory layout.
func (c Config) RuntimeLibrary() (string, error) {
	if c.RuntimeDir == "" {
		return "", fmt.Errorf("AI runtime directory not found")
	}
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x64"
	}
	dir := filepath.Join(c.RuntimeDir, runtime.GOOS+"-"+arch)
	var name string
	switch runtime.GOOS {
	case "windows":
		name = "onnxruntime.dll"
	case "darwin":
		name = "libonnxruntime.dylib"
	default:
		name = "libonnxruntime.so"
	}
	lib := filepath.Join(dir, name)
	if _, err := os.Stat(lib); err != nil {
		return "", fmt.Errorf("bundled onnxruntime library not found at %s: %w", lib, err)
	}
	return lib, nil
}

// ModelsAvailable reports whether the bundled model files are present.
func (c Config) ModelsAvailable() bool {
	if c.ModelsDir == "" {
		return false
	}
	for _, rel := range []string{
		"ram-plus/ram_plus_int8.onnx",
		"ram-plus/ram_tag_list.txt",
		"ram-plus/ram_tag_list_threshold.txt",
		"clip/vision_model_quantized.onnx",
		"clip/text_model_quantized.onnx",
		"clip/vocab.json",
		"clip/merges.txt",
	} {
		if _, err := os.Stat(filepath.Join(c.ModelsDir, filepath.FromSlash(rel))); err != nil {
			return false
		}
	}
	if _, err := c.RuntimeLibrary(); err != nil {
		return false
	}
	return true
}

// FaceModelsAvailable reports whether the optional YuNet + ArcFace face models
// are present. Face clustering stays off when only the core models exist.
func (c Config) FaceModelsAvailable() bool {
	if c.ModelsDir == "" {
		return false
	}
	for _, rel := range []string{faceDetectorModelRel, faceEmbedderModelRel} {
		if _, err := os.Stat(filepath.Join(c.ModelsDir, filepath.FromSlash(rel))); err != nil {
			return false
		}
	}
	if _, err := c.RuntimeLibrary(); err != nil {
		return false
	}
	return true
}
