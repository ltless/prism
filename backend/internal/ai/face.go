package ai

import (
	"fmt"
	"image"
	"math"
	"sort"

	"github.com/ltless/prism/internal/ort"
	"golang.org/x/image/draw"
)

const (
	faceDetectInputSize = 640
	faceEmbedInputSize  = 112
	// ArcFace w600k_r50 produces 512-d embeddings.
	faceEmbeddingDimensions = 512
	// Face quality gates: weak/small/blurry detections produce noisy
	// embeddings that are the main source of wrong merges.
	faceScoreThreshold = 0.7
	faceMinFacePx      = 40
	faceMinFaceFrac    = 0.025
	faceMinSharpness   = 20
	faceNMSThreshold   = 0.3
	maxFacesPerImage   = 64
	// faceClusterSimilarity is the minimum cosine similarity between a face
	// embedding and a person's centroid to join that person. ArcFace scores
	// same-identity pairs higher than SFace, but clustering centroids are
	// averaged and lookalikes exist, so stay conservative and let the user
	// merge genuine splits manually.
	faceClusterSimilarity = 0.55
	// faceClusterMargin rejects ambiguous faces whose similarity to the best
	// and second-best person is too close; they start a new person instead.
	faceClusterMargin = 0.05
	// faceManualMatchIOU matches a re-detected face to a previous manual
	// assignment/removal by its bounding box.
	faceManualMatchIOU = 0.5
)

const (
	faceDetectorModelRel = "faces/face_detection_yunet_2023mar.onnx"
	faceEmbedderModelRel = "faces/face_recognition_arcface_w600k_r50.onnx"
)

// Face is one detected, aligned and embedded face from an image.
type Face struct {
	// Normalized bounding box in original image coordinates (0..1).
	BoxX float32
	BoxY float32
	BoxW float32
	BoxH float32
	// Detection confidence.
	Score float32
	// Unit-normalized ArcFace embedding (512 dimensions).
	Embedding []float32
}

var faceStrides = []int{8, 16, 32}

type faceDetection struct {
	score     float32
	x1, y1    float32
	x2, y2    float32
	landmarks [5][2]float32
}

// FacesAvailable reports whether face detection/embedding sessions were loaded.
func (p *Pipeline) FacesAvailable() bool {
	return p != nil && p.faceDetector != nil && p.faceEmbedder != nil
}

// DetectFaces finds faces with YuNet and returns aligned ArcFace embeddings.
// It returns (nil, nil) when face models are not loaded or no face is found.
func (p *Pipeline) DetectFaces(img image.Image) ([]Face, error) {
	if !p.FacesAvailable() {
		return nil, nil
	}
	if img == nil {
		return nil, fmt.Errorf("nil image")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.detectFacesLocked(img)
}

func (p *Pipeline) detectFacesLocked(img image.Image) ([]Face, error) {
	b := img.Bounds()
	imgW, imgH := b.Dx(), b.Dy()
	if imgW <= 0 || imgH <= 0 {
		return nil, fmt.Errorf("invalid image dimensions")
	}

	data, scale := preprocessYuNet(img)
	outputs, err := p.runAll(p.faceDetector, p.faceDetector.Inputs[0].Name,
		[]int64{1, 3, faceDetectInputSize, faceDetectInputSize}, data)
	if err != nil {
		return nil, fmt.Errorf("YuNet inference: %w", err)
	}
	dets := decodeYuNet(outputs, scale, imgW, imgH)
	if len(dets) == 0 {
		return nil, nil
	}

	// Convert once per image instead of once per detected face.
	rgba := toRGBA(img)
	faces := make([]Face, 0, len(dets))
	for _, d := range dets {
		aligned := alignFace112(rgba, d.landmarks)
		if faceSharpness(aligned) < faceMinSharpness {
			continue
		}
		emb, err := p.run(p.faceEmbedder, p.faceEmbedder.Inputs[0].Name,
			[]int64{1, 3, faceEmbedInputSize, faceEmbedInputSize}, arcfaceInput(aligned))
		if err != nil {
			return nil, fmt.Errorf("ArcFace inference: %w", err)
		}
		if len(emb) != faceEmbeddingDimensions {
			return nil, fmt.Errorf("ArcFace output has %d dimensions, want %d", len(emb), faceEmbeddingDimensions)
		}
		NormalizeL2(emb)
		faces = append(faces, Face{
			BoxX:      clamp01(d.x1 / float32(imgW)),
			BoxY:      clamp01(d.y1 / float32(imgH)),
			BoxW:      clamp01((d.x2 - d.x1) / float32(imgW)),
			BoxH:      clamp01((d.y2 - d.y1) / float32(imgH)),
			Score:     d.score,
			Embedding: emb,
		})
	}
	return faces, nil
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// preprocessYuNet letterboxes the image into a 640x640 BGR tensor (0..255),
// matching OpenCV's blobFromImage defaults (no swapRB, no mean/scale).
func preprocessYuNet(src image.Image) ([]float32, float32) {
	const size = faceDetectInputSize
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	scale := math.Min(float64(size)/float64(w), float64(size)/float64(h))
	rw := int(math.Round(float64(w) * scale))
	rh := int(math.Round(float64(h) * scale))
	if rw < 1 {
		rw = 1
	}
	if rh < 1 {
		rh = 1
	}
	if rw > size {
		rw = size
	}
	if rh > size {
		rh = size
	}

	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.BiLinear.Scale(dst, image.Rect(0, 0, rw, rh), src, b, draw.Src, nil)

	out := make([]float32, 3*size*size)
	plane := size * size
	for y := 0; y < size; y++ {
		row := dst.Pix[y*dst.Stride:]
		for x := 0; x < size; x++ {
			px := row[x*4 : x*4+4]
			idx := y*size + x
			out[idx] = float32(px[2])         // B
			out[plane+idx] = float32(px[1])   // G
			out[2*plane+idx] = float32(px[0]) // R
		}
	}
	return out, float32(scale)
}

func decodeYuNet(outputs map[string][]float32, scale float32, imgW, imgH int) []faceDetection {
	var candidates []faceDetection
	minSide := min32(float32(imgW), float32(imgH))
	minFace := max32(faceMinFacePx, faceMinFaceFrac*minSide)
	for _, stride := range faceStrides {
		grid := faceDetectInputSize / stride
		cls := outputs[fmt.Sprintf("cls_%d", stride)]
		obj := outputs[fmt.Sprintf("obj_%d", stride)]
		bbox := outputs[fmt.Sprintf("bbox_%d", stride)]
		kps := outputs[fmt.Sprintf("kps_%d", stride)]
		cells := grid * grid
		if len(cls) < cells || len(obj) < cells || len(bbox) < cells*4 || len(kps) < cells*10 {
			continue
		}
		fstride := float32(stride)
		for r := 0; r < grid; r++ {
			for c := 0; c < grid; c++ {
				idx := r*grid + c
				clsScore := clamp01(cls[idx])
				objScore := clamp01(obj[idx])
				score := float32(math.Sqrt(float64(clsScore * objScore)))
				if score < faceScoreThreshold {
					continue
				}
				cx := (float32(c) + bbox[idx*4+0]) * fstride
				cy := (float32(r) + bbox[idx*4+1]) * fstride
				w := float32(math.Exp(float64(bbox[idx*4+2]))) * fstride
				h := float32(math.Exp(float64(bbox[idx*4+3]))) * fstride
				x1 := (cx - w/2) / scale
				y1 := (cy - h/2) / scale
				x2 := (cx + w/2) / scale
				y2 := (cy + h/2) / scale
				if x2 <= 0 || y2 <= 0 || x1 >= float32(imgW) || y1 >= float32(imgH) {
					continue
				}
				x1 = max32(0, x1)
				y1 = max32(0, y1)
				x2 = min32(float32(imgW), x2)
				y2 = min32(float32(imgH), y2)
				if min32(x2-x1, y2-y1) < minFace {
					continue
				}
				var landmarks [5][2]float32
				for n := 0; n < 5; n++ {
					landmarks[n][0] = (kps[idx*10+2*n] + float32(c)) * fstride / scale
					landmarks[n][1] = (kps[idx*10+2*n+1] + float32(r)) * fstride / scale
				}
				candidates = append(candidates, faceDetection{
					score:     score,
					x1:        x1,
					y1:        y1,
					x2:        x2,
					y2:        y2,
					landmarks: landmarks,
				})
			}
		}
	}

	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].score > candidates[j].score })
	kept := make([]faceDetection, 0, min(len(candidates), maxFacesPerImage))
	for _, cand := range candidates {
		if len(kept) >= maxFacesPerImage {
			break
		}
		overlap := false
		for _, k := range kept {
			if boxIOU(cand, k) > faceNMSThreshold {
				overlap = true
				break
			}
		}
		if !overlap {
			kept = append(kept, cand)
		}
	}
	return kept
}

func boxIOU(a, b faceDetection) float32 {
	ix1 := max32(a.x1, b.x1)
	iy1 := max32(a.y1, b.y1)
	ix2 := min32(a.x2, b.x2)
	iy2 := min32(a.y2, b.y2)
	iw := ix2 - ix1
	ih := iy2 - iy1
	if iw <= 0 || ih <= 0 {
		return 0
	}
	inter := iw * ih
	areaA := (a.x2 - a.x1) * (a.y2 - a.y1)
	areaB := (b.x2 - b.x1) * (b.y2 - b.y1)
	union := areaA + areaB - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

// Standard ArcFace 112x112 reference landmarks (right eye, left eye, nose
// tip, right mouth corner, left mouth corner).
var sfaceDstLandmarks = [5][2]float64{
	{38.2946, 51.6963},
	{73.5318, 51.5014},
	{56.0252, 71.7366},
	{41.5493, 92.3655},
	{70.7299, 92.2041},
}

func toRGBA(src image.Image) *image.RGBA {
	bounds := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, bounds.Min, draw.Src)
	return rgba
}

// alignFace112 aligns five YuNet landmarks to the ArcFace 112x112 reference
// template with a least-squares similarity transform (rotation + uniform scale
// + translation), then bilinearly samples the image into an RGB CHW tensor
// scaled 0..255.
func alignFace112(rgba *image.RGBA, srcLandmarks [5][2]float32) []float32 {
	var srcMeanX, srcMeanY, dstMeanX, dstMeanY float64
	for i := 0; i < 5; i++ {
		srcMeanX += float64(srcLandmarks[i][0])
		srcMeanY += float64(srcLandmarks[i][1])
		dstMeanX += sfaceDstLandmarks[i][0]
		dstMeanY += sfaceDstLandmarks[i][1]
	}
	srcMeanX /= 5
	srcMeanY /= 5
	dstMeanX /= 5
	dstMeanY /= 5

	var numA, numB, denom float64
	for i := 0; i < 5; i++ {
		sx := float64(srcLandmarks[i][0]) - srcMeanX
		sy := float64(srcLandmarks[i][1]) - srcMeanY
		dx := sfaceDstLandmarks[i][0] - dstMeanX
		dy := sfaceDstLandmarks[i][1] - dstMeanY
		// c = sum(d * conj(s)) / sum(|s|^2) for dst = c*src + t.
		numA += dx*sx + dy*sy
		numB += dy*sx - dx*sy
		denom += sx*sx + sy*sy
	}
	a, b := 1.0, 0.0
	if denom > 1e-12 {
		a = numA / denom
		b = numB / denom
	}
	// Translation: dst = c*src + t, with c = a + ib.
	tx := dstMeanX - (a*srcMeanX - b*srcMeanY)
	ty := dstMeanY - (b*srcMeanX + a*srcMeanY)
	c2 := a*a + b*b
	if c2 < 1e-12 {
		a, b, c2 = 1, 0, 1
		tx = dstMeanX - srcMeanX
		ty = dstMeanY - srcMeanY
	}

	w, h := rgba.Bounds().Dx(), rgba.Bounds().Dy()

	const size = faceEmbedInputSize
	out := make([]float32, 3*size*size)
	plane := size * size
	for v := 0; v < size; v++ {
		for u := 0; u < size; u++ {
			// Inverse of [[a, -b], [b, a]].
			dx := float64(u) - tx
			dy := float64(v) - ty
			sx := (a*dx + b*dy) / c2
			sy := (-b*dx + a*dy) / c2
			r, g, bl := sampleRGBA(rgba, w, h, sx, sy)
			idx := v*size + u
			out[idx] = r
			out[plane+idx] = g
			out[2*plane+idx] = bl
		}
	}
	return out
}

// arcfaceInput converts aligned 0..255 RGB pixels to ArcFace's normalized
// CHW tensor: (x - 127.5) / 127.5.
func arcfaceInput(aligned []float32) []float32 {
	out := make([]float32, len(aligned))
	for i, v := range aligned {
		out[i] = (v - 127.5) / 127.5
	}
	return out
}

// faceSharpness returns the variance of the Laplacian over a grayscale
// aligned face. Flat or motion-blurred faces score low and are skipped.
func faceSharpness(rgb []float32) float32 {
	const size = faceEmbedInputSize
	plane := size * size
	if len(rgb) < 3*plane {
		return 0
	}
	gray := make([]float32, plane)
	for i := 0; i < plane; i++ {
		gray[i] = 0.299*rgb[i] + 0.587*rgb[plane+i] + 0.114*rgb[2*plane+i]
	}
	var sum, sumSq float64
	n := 0
	for y := 1; y < size-1; y++ {
		row := y * size
		for x := 1; x < size-1; x++ {
			idx := row + x
			lap := gray[idx-1] + gray[idx+1] + gray[idx-size] + gray[idx+size] - 4*gray[idx]
			sum += float64(lap)
			sumSq += float64(lap * lap)
			n++
		}
	}
	if n == 0 {
		return 0
	}
	mean := sum / float64(n)
	return float32(sumSq/float64(n) - mean*mean)
}

// sampleRGBA bilinearly samples RGB at (x,y); out-of-bounds taps are black,
// mirroring OpenCV warpAffine INTER_LINEAR with a constant zero border.
func sampleRGBA(img *image.RGBA, w, h int, x, y float64) (float32, float32, float32) {
	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	fx := float32(x - float64(x0))
	fy := float32(y - float64(y0))

	var r, g, b float32
	sample := func(px, py int, weight float32) {
		if weight == 0 || px < 0 || py < 0 || px >= w || py >= h {
			return
		}
		off := py*img.Stride + px*4
		r += float32(img.Pix[off]) * weight
		g += float32(img.Pix[off+1]) * weight
		b += float32(img.Pix[off+2]) * weight
	}
	w00 := (1 - fx) * (1 - fy)
	w10 := fx * (1 - fy)
	w01 := (1 - fx) * fy
	w11 := fx * fy
	sample(x0, y0, w00)
	sample(x0+1, y0, w10)
	sample(x0, y0+1, w01)
	sample(x0+1, y0+1, w11)
	return r, g, b
}

func (p *Pipeline) runAll(sess *ort.Session, inputName string, shape []int64, data any) (map[string][]float32, error) {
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
	res := make(map[string][]float32, len(outputs))
	for name, out := range outputs {
		raw, err := ort.GetTensorData[float32](out)
		if err != nil {
			return nil, fmt.Errorf("read output %s: %w", name, err)
		}
		cp := make([]float32, len(raw))
		copy(cp, raw)
		res[name] = cp
	}
	return res, nil
}
