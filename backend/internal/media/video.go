package media

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type VideoMetadata struct {
	Duration int    `json:"duration"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Codec    string `json:"codec"`
}

func ExtractVideoMetadata(filePath string) (*VideoMetadata, error) {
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
		return nil, fmt.Errorf("ffprobe: %w", err)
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
		return nil, fmt.Errorf("parse ffprobe output: %w", err)
	}

	if len(result.Streams) == 0 {
		return nil, fmt.Errorf("no video stream found")
	}

	s := result.Streams[0]
	var duration float64
	if s.Duration != "" {
		duration = parseFloat(s.Duration)
	} else if result.Format.Duration != "" {
		duration = parseFloat(result.Format.Duration)
	}

	return &VideoMetadata{
		Duration: int(duration),
		Width:    s.Width,
		Height:   s.Height,
		Codec:    s.Codec,
	}, nil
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
