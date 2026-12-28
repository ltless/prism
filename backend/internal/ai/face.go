package ai

import (
	"fmt"
	"image"

	"github.com/ltless/prism/internal/ort"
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
