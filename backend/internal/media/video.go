package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type VideoMetadata struct {
	Duration int    `json:"duration"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Codec    string `json:"codec"`
}

func ExtractVideoMetadata(filePath string) (*VideoMetadata, error) {
	meta, _, err := probeVideoMetadata(filePath)
	return meta, err
}

// probeVideoMetadata runs ffprobe once and returns both the rounded metadata
// and the exact duration in seconds (frame sampling needs sub-second precision).
func probeVideoMetadata(filePath string) (*VideoMetadata, float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	args := []string{
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height,codec_name,duration",
		"-show_entries", "format=duration",
		"-of", "json",
		filePath,
	}
	cmd := exec.CommandContext(ctx, "ffprobe", args...)
	out, err := cmd.Output()
	if err != nil {
		return nil, 0, fmt.Errorf("ffprobe: %w", err)
	}

	var result struct {
		Streams []struct {
			Width    int    `json:"width"`
			Height   int    `json:"height"`
			Codec    string `json:"codec_name"`
			Duration string `json:"duration"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return nil, 0, fmt.Errorf("parse ffprobe output: %w", err)
	}

	if len(result.Streams) == 0 {
		return nil, 0, fmt.Errorf("no video stream found")
	}

	s := result.Streams[0]
	var duration float64
	if s.Duration != "" {
		duration = parseFloat(s.Duration)
	}
	if duration <= 0 && result.Format.Duration != "" {
		duration = parseFloat(result.Format.Duration)
	}

	return &VideoMetadata{
		Duration: int(duration),
		Width:    s.Width,
		Height:   s.Height,
		Codec:    s.Codec,
	}, duration, nil
}

func parseFloat(s string) float64 {
	var f float64
	fmt.Sscanf(s, "%f", &f)
	return f
}

const videoThumbSeek = "1"

func GenerateVideoThumbnail(inputPath, outputPath string) error {
	// Seek 1s in so the frame is past a black intro.
	err := runFFmpegThumbnail(inputPath, outputPath, []string{"-ss", videoThumbSeek})
	if err == nil {
		return nil
	}
	// Clips shorter than the seek point yield no frame; retry from the start.
	return runFFmpegThumbnail(inputPath, outputPath, nil)
}

// GenerateImageThumbnailViaFFmpeg handles formats the Go stdlib cannot decode
// (HEIC/HEIF, AVIF-in-HEIF). ffmpeg with libheif reads them; without it the
// command fails and the caller logs it.
func GenerateImageThumbnailViaFFmpeg(inputPath, outputPath string) error {
	return runFFmpegThumbnail(inputPath, outputPath, nil)
}

func runFFmpegThumbnail(inputPath, outputPath string, extraArgs []string) error {
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return fmt.Errorf("create thumb dir: %w", err)
	}

	// Set 15 second timeout for thumbnail generation
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	args := append([]string{"-i", inputPath}, extraArgs...)
	args = append(args,
		"-vframes", "1",
		"-vf", "scale=400:-1",
		"-y",
		outputPath,
	)
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stderr = nil // Suppress ffmpeg output

	if err := cmd.Run(); err != nil {
		// Check if it was a timeout
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("ffmpeg thumbnail timeout after 15s")
		}
		return fmt.Errorf("ffmpeg thumbnail: %w", err)
	}
	return nil
}

const (
	videoFrameDefaultLimit = 5
	videoFrameMaxLimit     = 12
	videoFrameTimeout      = 20 * time.Second
)

// ExtractVideoFrames samples up to maxFrames evenly spaced frames from a
// plaintext video into outputDir as JPEG files and returns their paths.
// Each sample is taken at the midpoint of its segment so black intros and
// credits are skipped. Requires ffmpeg/ffprobe on PATH (same as thumbnails).
func ExtractVideoFrames(ctx context.Context, inputPath, outputDir string, maxFrames int) ([]string, error) {
	if maxFrames <= 0 {
		maxFrames = videoFrameDefaultLimit
	}
	if maxFrames > videoFrameMaxLimit {
		maxFrames = videoFrameMaxLimit
	}
	_, duration, err := probeVideoMetadata(inputPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return nil, fmt.Errorf("create frame dir: %w", err)
	}

	frames := make([]string, 0, maxFrames)
	var firstErr error
	for i := 0; i < maxFrames; i++ {
		if duration <= 0 && i > 0 {
			break
		}
		ts := 0.0
		if duration > 0 {
			ts = duration * (float64(i) + 0.5) / float64(maxFrames)
		}
		out := filepath.Join(outputDir, fmt.Sprintf("frame-%02d.jpg", i))
		if err := extractVideoFrame(ctx, inputPath, out, ts); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		frames = append(frames, out)
	}
	if len(frames) == 0 {
		if firstErr == nil {
			firstErr = fmt.Errorf("no video frames extracted")
		}
		return nil, firstErr
	}
	return frames, nil
}

func extractVideoFrame(ctx context.Context, inputPath, outputPath string, ts float64) error {
	cmdCtx, cancel := context.WithTimeout(ctx, videoFrameTimeout)
	defer cancel()

	args := []string{
		"-v", "error",
		"-ss", strconv.FormatFloat(ts, 'f', 3, 64),
		"-i", inputPath,
		"-frames:v", "1",
		"-an",
		"-vf", "scale=768:768:force_original_aspect_ratio=decrease",
		"-q:v", "3",
		"-y",
		outputPath,
	}
	cmd := exec.CommandContext(cmdCtx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if cmdCtx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("ffmpeg frame extraction timeout after %s", videoFrameTimeout)
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			if len(msg) > 300 {
				msg = msg[:300]
			}
			return fmt.Errorf("ffmpeg frame extraction at %.2fs: %w: %s", ts, err, msg)
		}
		return fmt.Errorf("ffmpeg frame extraction at %.2fs: %w", ts, err)
	}
	fi, err := os.Stat(outputPath)
	if err != nil || fi.Size() == 0 {
		return fmt.Errorf("ffmpeg produced no frame at %.2fs", ts)
	}
	return nil
}
