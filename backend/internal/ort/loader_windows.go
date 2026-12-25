//go:build windows

package ort

import (
	"os"
	"path/filepath"

	"github.com/ltless/prism/internal/ort/internal/sys"
)

// preloadDependencies loads sibling runtime DLLs (notably DirectML.dll) before
// onnxruntime.dll so that its delay/import lookup can resolve them.
func preloadDependencies(libraryPath string) {
	dir := filepath.Dir(libraryPath)
	for _, name := range []string{"DirectML.dll"} {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err != nil {
			continue
		}
		// Intentionally keep the handle loaded for the lifetime of onnxruntime.
		_, _ = sys.LoadLibrary(p)
	}
}
