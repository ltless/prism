package media

import (
	"context"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestExtractVideoFrames(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not on PATH")
	}

	dir := t.TempDir()
	input := filepath.Join(dir, "clip.mp4")
	gen := exec.Command("ffmpeg",
		"-v", "error",
		"-f", "lavfi",
		"-i", "color=c=blue:s=64x64:d=2:r=10",
		"-c:v", "mpeg4",
		"-pix_fmt", "yuv420p",
		"-y", input)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg could not generate test clip: %v: %s", err, out)
	}

	meta, err := ExtractVideoMetadata(input)
	if err != nil {
		t.Fatalf("ExtractVideoMetadata: %v", err)
	}
	if meta.Width != 64 || meta.Height != 64 || meta.Duration != 2 {
		t.Fatalf("unexpected metadata: %+v", meta)
	}

	outDir := filepath.Join(dir, "frames")
	frames, err := ExtractVideoFrames(context.Background(), input, outDir, 5)
	if err != nil {
		t.Fatalf("ExtractVideoFrames: %v", err)
	}
	if len(frames) != 5 {
		t.Fatalf("got %d frames, want 5", len(frames))
	}
	for _, path := range frames {
		f, err := os.Open(path)
		if err != nil {
			t.Fatalf("open frame %s: %v", path, err)
		}
		cfg, err := jpeg.DecodeConfig(f)
		f.Close()
		if err != nil {
			t.Fatalf("decode frame %s: %v", path, err)
		}
		if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 768 || cfg.Height > 768 {
			t.Fatalf("unexpected frame dimensions %dx%d", cfg.Width, cfg.Height)
		}
	}
}
