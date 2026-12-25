package ai

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// maxDecodePixels bounds decoded image allocations (decompression bombs).
const maxDecodePixels = 100_000_000

// DecodeImage decodes an image file into RGBA.
func DecodeImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, fmt.Errorf("decode image config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("invalid image dimensions %dx%d", cfg.Width, cfg.Height)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxDecodePixels {
		return nil, fmt.Errorf("image too large: %dx%d", cfg.Width, cfg.Height)
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	return img, nil
}

// preprocessRAMSquash produces the RAM++ input tensor: RGB, squash-resized to
// 384x384 with bilinear filtering, ImageNet normalization, CHW layout.
func preprocessRAMSquash(src image.Image) []float32 {
	const size = 384
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return rgbToCHW(dst, size, size,
		[3]float32{0.485, 0.456, 0.406},
		[3]float32{0.229, 0.224, 0.225})
}

// preprocessCLIP mirrors CLIPImageProcessor: resize the shortest edge to 224
// preserving aspect ratio, center crop 224x224, CLIP normalization, CHW.
func preprocessCLIP(src image.Image) []float32 {
	const size = 224
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	scale := float64(size) / float64(min(w, h))
	newW := int(math.Round(float64(w) * scale))
	newH := int(math.Round(float64(h) * scale))
	if newW < size {
		newW = size
	}
	if newH < size {
		newH = size
	}

	resized := image.NewRGBA(image.Rect(0, 0, newW, newH))
	draw.CatmullRom.Scale(resized, resized.Bounds(), src, src.Bounds(), draw.Src, nil)

	offX := (newW - size) / 2
	offY := (newH - size) / 2
	crop := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Copy(crop, image.Point{}, resized, image.Rect(offX, offY, offX+size, offY+size), draw.Src, nil)

	return rgbToCHW(crop, size, size,
		[3]float32{0.48145466, 0.4578275, 0.40821073},
		[3]float32{0.26862954, 0.26130258, 0.27577711})
}

func rgbToCHW(img *image.RGBA, w, h int, mean, std [3]float32) []float32 {
	out := make([]float32, 3*w*h)
	plane := w * h
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			px := row[x*4 : x*4+4]
			// Straight alpha RGB values; transparent pixels keep raw color.
			r := float32(px[0]) / 255
			g := float32(px[1]) / 255
			bl := float32(px[2]) / 255
			idx := y*w + x
			out[idx] = (r - mean[0]) / std[0]
			out[plane+idx] = (g - mean[1]) / std[1]
			out[2*plane+idx] = (bl - mean[2]) / std[2]
		}
	}
	return out
}
