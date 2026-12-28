package media

import (
	"fmt"
	"image"
	"math"

	"golang.org/x/image/draw"
)

// extractPalette downsamples src to 32x32, averages RGB into 16-step buckets,
// picks up to 5 dominant visually-distinct colours and returns hex strings.
func extractPalette(src image.Image) []string {
	dst := image.NewRGBA(image.Rect(0, 0, 32, 32))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)

	type bucket struct {
		rSum, gSum, bSum uint64
		count            uint64
	}
	buckets := make(map[[3]uint8]*bucket)

	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			off := (y*32 + x) * 4
			r := dst.Pix[off]
			g := dst.Pix[off+1]
			b := dst.Pix[off+2]
			key := [3]uint8{r / 16 * 16, g / 16 * 16, b / 16 * 16}
			if _, ok := buckets[key]; !ok {
				buckets[key] = &bucket{}
			}
			buckets[key].rSum += uint64(r)
			buckets[key].gSum += uint64(g)
			buckets[key].bSum += uint64(b)
			buckets[key].count++
		}
	}

	type paletteColor struct {
		r, g, b uint8
		count   uint64
	}
	var colors []paletteColor
	for _, b := range buckets {
		colors = append(colors, paletteColor{
			r:     uint8(b.rSum / b.count),
			g:     uint8(b.gSum / b.count),
			b:     uint8(b.bSum / b.count),
			count: b.count,
		})
	}

	// Bubble sort descending by pixel count; the bucket list is tiny.
	for i := 0; i < len(colors); i++ {
		for j := i + 1; j < len(colors); j++ {
			if colors[j].count > colors[i].count {
				colors[i], colors[j] = colors[j], colors[i]
			}
		}
	}

	const minDist = 45.0
	var selected []paletteColor
	dist := func(a, b paletteColor) float64 {
		dr := float64(a.r) - float64(b.r)
		dg := float64(a.g) - float64(b.g)
		db := float64(a.b) - float64(b.b)
		return math.Sqrt(dr*dr + dg*dg + db*db)
	}

	for _, c := range colors {
		tooClose := false
		for _, s := range selected {
			if dist(c, s) < minDist {
				tooClose = true
				break
			}
		}
		if !tooClose {
			selected = append(selected, c)
			if len(selected) >= 5 {
				break
			}
		}
	}

	palette := make([]string, 0, len(selected))
	for _, c := range selected {
		palette = append(palette, fmt.Sprintf("#%02x%02x%02x", c.r, c.g, c.b))
	}
	return palette
}
