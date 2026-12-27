package ai

import (
	"context"
	"database/sql"
	"image"
	"image/color"
	"math"
	"strconv"
	"testing"

	"github.com/ltless/prism/internal/db"
)

func TestPreprocessYuNetLetterboxesInBGR(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.SetRGBA(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	src.SetRGBA(1, 0, color.RGBA{R: 40, G: 50, B: 60, A: 255})

	data, scale := preprocessYuNet(src)
	if len(data) != 3*640*640 {
		t.Fatalf("expected 3x640x640 tensor, got %d values", len(data))
	}
	if math.Abs(float64(scale)-320) > 1e-4 {
		t.Fatalf("expected scale 320, got %v", scale)
	}
	plane := 640 * 640
	at := func(x, y int) (float32, float32, float32) {
		idx := y*640 + x
		return data[idx], data[plane+idx], data[2*plane+idx]
	}
	b, g, r := at(10, 10)
	if r != 10 || g != 20 || b != 30 {
		t.Fatalf("left pixel = BGR(%v,%v,%v), want (30,20,10)", b, g, r)
	}
	b, g, r = at(500, 10)
	if r != 40 || g != 50 || b != 60 {
		t.Fatalf("right pixel = BGR(%v,%v,%v), want (60,50,40)", b, g, r)
	}
	b, g, r = at(500, 500)
	if r != 0 || g != 0 || b != 0 {
		t.Fatalf("letterbox pad = BGR(%v,%v,%v), want zero", b, g, r)
	}
}

func TestDecodeYuNetBoxesLandmarksAndNMS(t *testing.T) {
	outputs := map[string][]float32{}
	for _, stride := range faceStrides {
		grid := faceDetectInputSize / stride
		cells := grid * grid
		outputs["cls_"+strconv.Itoa(stride)] = make([]float32, cells)
		outputs["obj_"+strconv.Itoa(stride)] = make([]float32, cells)
		outputs["bbox_"+strconv.Itoa(stride)] = make([]float32, cells*4)
		outputs["kps_"+strconv.Itoa(stride)] = make([]float32, cells*10)
	}

	// Highest-scoring face on stride 8 at cell (row=10, col=20).
	{
		idx := 10*80 + 20
		outputs["cls_8"][idx] = 0.81
		outputs["obj_8"][idx] = 1
		bbox := outputs["bbox_8"][idx*4:]
		bbox[0], bbox[1] = 0.5, 0.5
		bbox[2], bbox[3] = float32(math.Log(3)), float32(math.Log(3))
		kps := outputs["kps_8"][idx*10:]
		for n := 0; n < 5; n++ {
			kps[2*n], kps[2*n+1] = 0.25, 0.75
		}
	}
	// Overlapping lower-score duplicate on stride 16 at the same input center.
	{
		idx := 5*40 + 10
		outputs["cls_16"][idx] = 0.49 // sqrt(0.49) = 0.7
		outputs["obj_16"][idx] = 1
		bbox := outputs["bbox_16"][idx*4:]
		bbox[0], bbox[1] = 0.25, 0.25
		bbox[2], bbox[3] = 0, float32(math.Log(1.25))
	}
	// Distant face on stride 32 that must survive NMS.
	{
		idx := 1*20 + 1
		outputs["cls_32"][idx] = 0.64 // 0.8
		outputs["obj_32"][idx] = 1
		bbox := outputs["bbox_32"][idx*4:]
		bbox[0], bbox[1] = 0.5, 0.5
		bbox[2], bbox[3] = 0, 0
	}

	// scale 0.5 maps input coordinates to a 1280x960 original.
	dets := decodeYuNet(outputs, 0.5, 1280, 960)
	if len(dets) != 2 {
		t.Fatalf("expected 2 detections after NMS, got %d: %+v", len(dets), dets)
	}
	first := dets[0]
	if first.score < 0.899 || first.score > 0.901 {
		t.Fatalf("first score = %v, want ~0.9", first.score)
	}
	// Real image coordinates: cx=328, cy=168, w=48, h=48 => x1=304,y1=144,x2=352,y2=192
	near := func(got, want float32) bool { return math.Abs(float64(got-want)) < 0.01 }
	if !near(first.x1, 304) || !near(first.y1, 144) || !near(first.x2, 352) || !near(first.y2, 192) {
		t.Fatalf("unexpected first box: (%v,%v)-(%v,%v)", first.x1, first.y1, first.x2, first.y2)
	}
	wantLX := float32((0.25 + 20) * 16)
	wantLY := float32((0.75 + 10) * 16)
	for n := 0; n < 5; n++ {
		if math.Abs(float64(first.landmarks[n][0]-wantLX)) > 1e-3 ||
			math.Abs(float64(first.landmarks[n][1]-wantLY)) > 1e-3 {
			t.Fatalf("landmark %d = %v, want (%v,%v)", n, first.landmarks[n], wantLX, wantLY)
		}
	}
	if dets[1].score < 0.79 || dets[1].score > 0.81 {
		t.Fatalf("second score = %v, want 0.8", dets[1].score)
	}
}

func TestDecodeYuNetFiltersBelowThresholdAndTinyBoxes(t *testing.T) {
	outputs := map[string][]float32{}
	for _, stride := range faceStrides {
		grid := faceDetectInputSize / stride
		cells := grid * grid
		outputs["cls_"+strconv.Itoa(stride)] = make([]float32, cells)
		outputs["obj_"+strconv.Itoa(stride)] = make([]float32, cells)
		outputs["bbox_"+strconv.Itoa(stride)] = make([]float32, cells*4)
		outputs["kps_"+strconv.Itoa(stride)] = make([]float32, cells*10)
	}
	// Below score threshold.
	outputs["cls_8"][0] = 0.25
	outputs["obj_8"][0] = 1
	// Score 0.632 clears the old 0.6 bar but not the stricter 0.7 gate.
	outputs["cls_8"][1] = 0.4
	outputs["obj_8"][1] = 1
	bbox := outputs["bbox_8"][1*4:]
	bbox[2], bbox[3] = 2, 2
	// Passing score but tiny (exp(-5)*8 ~= 0.05 px).
	outputs["cls_16"][5] = 0.9
	outputs["obj_16"][5] = 1
	bbox = outputs["bbox_16"][5*4:]
	bbox[2], bbox[3] = -5, -5
	// Passing score on a large image but a 32px face (below 40px gate).
	outputs["cls_16"][6] = 0.9
	outputs["obj_16"][6] = 1
	bbox = outputs["bbox_16"][6*4:]
	bbox[0], bbox[1] = 0.5, 0.5
	bbox[2], bbox[3] = float32(math.Log(2)), float32(math.Log(2))

	if dets := decodeYuNet(outputs, 1, 640, 480); len(dets) != 0 {
		t.Fatalf("expected no detections, got %+v", dets)
	}
}

func TestArcFaceInputNormalizesPixels(t *testing.T) {
	out := arcfaceInput([]float32{0, 127.5, 255})
	if math.Abs(float64(out[0]+1)) > 1e-5 || math.Abs(float64(out[1])) > 1e-5 || math.Abs(float64(out[2]-1)) > 1e-5 {
		t.Fatalf("normalized = %v, want [-1, 0, 1]", out)
	}
}

func TestFaceSharpnessSeparatesFlatAndDetailedFaces(t *testing.T) {
	const size = faceEmbedInputSize
	flat := make([]float32, 3*size*size)
	if got := faceSharpness(flat); got != 0 {
		t.Fatalf("flat sharpness = %v, want 0", got)
	}
	sharp := make([]float32, 3*size*size)
	plane := size * size
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			v := float32(0)
			if (x+y)%2 == 0 {
				v = 200
			}
			sharp[y*size+x] = v
			sharp[plane+y*size+x] = v
			sharp[2*plane+y*size+x] = v
		}
	}
	if got := faceSharpness(sharp); got < faceMinSharpness {
		t.Fatalf("checkerboard sharpness = %v, want >= %v", got, faceMinSharpness)
	}
}

func TestAlignFace112IdentityPreservesRGB(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, faceEmbedInputSize, faceEmbedInputSize))
	for y := 0; y < faceEmbedInputSize; y++ {
		for x := 0; x < faceEmbedInputSize; x++ {
			if x < 56 {
				src.SetRGBA(x, y, color.RGBA{R: 250, G: 10, B: 20, A: 255})
			} else {
				src.SetRGBA(x, y, color.RGBA{R: 10, G: 20, B: 250, A: 255})
			}
		}
	}
	var landmarks [5][2]float32
	for i := range landmarks {
		landmarks[i][0] = float32(sfaceDstLandmarks[i][0])
		landmarks[i][1] = float32(sfaceDstLandmarks[i][1])
	}
	out := alignFace112(src, landmarks)
	const size = faceEmbedInputSize
	plane := size * size
	if len(out) != 3*plane {
		t.Fatalf("expected %d values, got %d", 3*plane, len(out))
	}
	near := func(got, want float32) bool { return math.Abs(float64(got-want)) < 0.5 }
	idx := 50*size + 20
	if !near(out[idx], 250) || !near(out[plane+idx], 10) || !near(out[2*plane+idx], 20) {
		t.Fatalf("left pixel = RGB(%v,%v,%v), want (250,10,20)", out[idx], out[plane+idx], out[2*plane+idx])
	}
	idx = 50*size + 90
	if !near(out[idx], 10) || !near(out[plane+idx], 20) || !near(out[2*plane+idx], 250) {
		t.Fatalf("right pixel = RGB(%v,%v,%v), want (10,20,250)", out[idx], out[plane+idx], out[2*plane+idx])
	}
}

func TestAlignFace112ScalesSourceLandmarks(t *testing.T) {
	// Landmarks at 2x the template scale should map a 224x224 source down to
	// the 112x112 crop (i.e. sampling every other pixel with the same pattern).
	src := image.NewRGBA(image.Rect(0, 0, 224, 224))
	for y := 0; y < 224; y++ {
		for x := 0; x < 224; x++ {
			if x < 112 {
				src.SetRGBA(x, y, color.RGBA{R: 240, G: 0, B: 0, A: 255})
			} else {
				src.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 240, A: 255})
			}
		}
	}
	var landmarks [5][2]float32
	for i := range landmarks {
		landmarks[i][0] = float32(sfaceDstLandmarks[i][0] * 2)
		landmarks[i][1] = float32(sfaceDstLandmarks[i][1] * 2)
	}
	out := alignFace112(src, landmarks)
	const size = faceEmbedInputSize
	plane := size * size
	left := 50*size + 20
	right := 50*size + 90
	if out[left] < 200 || out[2*plane+left] > 20 {
		t.Fatalf("left crop pixel = RGB(%v,%v,%v), want red", out[left], out[plane+left], out[2*plane+left])
	}
	if out[right] > 20 || out[2*plane+right] < 200 {
		t.Fatalf("right crop pixel = RGB(%v,%v,%v), want blue", out[right], out[plane+right], out[2*plane+right])
	}
}

func TestPersistFacesClustersByCosineAndReindex(t *testing.T) {
	_, tdb, _, uid := setupAIDB(t)
	ctx := context.Background()
	for _, id := range []string{"m2", "m3", "m4"} {
		if _, err := tdb.Exec(ctx, `INSERT INTO media (id, user_id, title, file_path, mime_type, size, hash, created_at, updated_at)
			VALUES ($1, $2, $3, $4, 'image/jpeg', 100, $5, 2, 2)`,
			id, uid, id, id+".jpg", "hash-"+id); err != nil {
			t.Fatalf("insert media %s: %v", id, err)
		}
	}

	vec := func(dim int) []float32 {
		v := make([]float32, faceEmbeddingDimensions)
		v[dim] = 1
		return v
	}
	e0 := vec(0)
	e1 := vec(1)
	mixed := make([]float32, faceEmbeddingDimensions)
	mixed[0], mixed[1] = 0.8, 0.6

	run := func(mediaID string, faces []Face) {
		t.Helper()
		tx, err := tdb.Begin(ctx)
		if err != nil {
			t.Fatalf("begin %s: %v", mediaID, err)
		}
		defer tx.Rollback()
		if err := persistFaces(ctx, tx, uid, mediaID, faces, 100); err != nil {
			t.Fatalf("persistFaces %s: %v", mediaID, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit %s: %v", mediaID, err)
		}
	}
	face := func(emb []float32) Face {
		return Face{BoxX: 0.1, BoxY: 0.2, BoxW: 0.3, BoxH: 0.4, Score: 0.9, Embedding: emb}
	}
	personIDFor := func(mediaID string) string {
		t.Helper()
		var id string
		if err := tdb.QueryRow(ctx,
			`SELECT person_id FROM media_faces WHERE user_id = $1 AND media_id = $2 LIMIT 1`, uid, mediaID).Scan(&id); err != nil {
			t.Fatalf("person for %s: %v", mediaID, err)
		}
		return id
	}
	countPeople := func() int {
		t.Helper()
		var n int
		if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM people WHERE user_id = $1`, uid).Scan(&n); err != nil {
			t.Fatalf("count people: %v", err)
		}
		return n
	}

	run("m1", []Face{face(e0)})
	personA := personIDFor("m1")
	run("m2", []Face{face(e0)})
	if got := personIDFor("m2"); got != personA {
		t.Fatalf("m2 joined %s, want %s", got, personA)
	}
	run("m3", []Face{face(e1)})
	personB := personIDFor("m3")
	if personB == personA {
		t.Fatal("orthogonal embedding must start a new person")
	}

	// Two faces in one photo, one per cluster.
	run("m4", []Face{face(mixed), face(e1)})
	rows, err := tdb.Query(ctx, `SELECT DISTINCT person_id FROM media_faces WHERE media_id = 'm4' ORDER BY person_id`)
	if err != nil {
		t.Fatalf("m4 persons: %v", err)
	}
	var m4Persons []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatalf("scan m4 person: %v", err)
		}
		m4Persons = append(m4Persons, id)
	}
	rows.Close()
	if len(m4Persons) != 2 {
		t.Fatalf("m4 should span 2 people, got %v", m4Persons)
	}
	hasA, hasB := false, false
	for _, id := range m4Persons {
		hasA = hasA || id == personA
		hasB = hasB || id == personB
	}
	if !hasA || !hasB {
		t.Fatalf("m4 persons = %v, want %s and %s", m4Persons, personA, personB)
	}
	var aCount, bCount int
	if err := tdb.QueryRow(ctx, `SELECT face_count FROM people WHERE id = $1`, personA).Scan(&aCount); err != nil {
		t.Fatalf("load person A: %v", err)
	}
	if err := tdb.QueryRow(ctx, `SELECT face_count FROM people WHERE id = $1`, personB).Scan(&bCount); err != nil {
		t.Fatalf("load person B: %v", err)
	}
	if aCount != 3 || bCount != 2 {
		t.Fatalf("counts after m4: A=%d B=%d, want 3/2", aCount, bCount)
	}

	// Re-index m4 with no faces: its faces are removed and the cluster counts
	// shrink again without leaving ghost people.
	run("m4", nil)
	if err := tdb.QueryRow(ctx, `SELECT face_count FROM people WHERE id = $1`, personA).Scan(&aCount); err != nil {
		t.Fatalf("reload person A: %v", err)
	}
	if err := tdb.QueryRow(ctx, `SELECT face_count FROM people WHERE id = $1`, personB).Scan(&bCount); err != nil {
		t.Fatalf("reload person B: %v", err)
	}
	if aCount != 2 || bCount != 1 {
		t.Fatalf("counts after clearing m4: A=%d B=%d, want 2/1", aCount, bCount)
	}
	var m4Faces int
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM media_faces WHERE media_id = 'm4'`).Scan(&m4Faces); err != nil {
		t.Fatalf("count m4 faces: %v", err)
	}
	if m4Faces != 0 {
		t.Fatalf("m4 should have no faces, got %d", m4Faces)
	}

	// Clearing m3 (B's only face) removes person B entirely.
	run("m3", nil)
	if got := countPeople(); got != 1 {
		t.Fatalf("expected 1 remaining person, got %d", got)
	}
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM people WHERE id = $1`, personB).Scan(&bCount); err != nil {
		t.Fatalf("count person B: %v", err)
	}
	if bCount != 0 {
		t.Fatal("empty person B should be deleted")
	}

	var raw []byte
	if err := tdb.QueryRow(ctx, `SELECT centroid FROM people WHERE id = $1`, personA).Scan(&raw); err != nil {
		t.Fatalf("load centroid: %v", err)
	}
	centroid, err := DecodeEmbedding(raw)
	if err != nil {
		t.Fatalf("decode centroid: %v", err)
	}
	if norm := Dot(centroid, centroid); math.Abs(float64(norm-1)) > 1e-3 {
		t.Fatalf("centroid norm = %v, want 1", norm)
	}
	if centroid[0] < 0.999 {
		t.Fatalf("centroid should point along e0, got first component %v", centroid[0])
	}
}

func TestMatchFaceClusterRequiresThresholdAndMargin(t *testing.T) {
	base := make([]float32, faceEmbeddingDimensions)
	base[0] = 1
	other := make([]float32, faceEmbeddingDimensions)
	other[1] = 1
	clusters := []faceCluster{
		{id: "a", centroid: base, count: 2},
		{id: "b", centroid: other, count: 1},
	}

	// Clearly above the threshold and far from the runner-up.
	high := make([]float32, faceEmbeddingDimensions)
	high[0], high[1] = 0.8, 0.6
	if got := matchFaceCluster(clusters, high); got != 0 {
		t.Fatalf("high match = %d, want cluster 0", got)
	}

	// Unrelated to both clusters (cosine 0 < 0.55).
	low := make([]float32, faceEmbeddingDimensions)
	low[2] = 1
	if got := matchFaceCluster(clusters, low); got != -1 {
		t.Fatalf("low match = %d, want -1", got)
	}

	// Equally close to both clusters: ambiguous, must start a new person.
	ambiguous := make([]float32, faceEmbeddingDimensions)
	ambiguous[0], ambiguous[1] = float32(1/math.Sqrt2), float32(1/math.Sqrt2)
	if got := matchFaceCluster(clusters, ambiguous); got != -1 {
		t.Fatalf("ambiguous match = %d, want -1", got)
	}
}

func TestPersistFacesManualOverridesSurviveReindex(t *testing.T) {
	_, tdb, _, uid := setupAIDB(t)
	ctx := context.Background()
	insertReclusterMedia(t, tdb, uid, "m2", "m3")
	runFaces := func(mediaID string, faces []Face) {
		t.Helper()
		tx, err := tdb.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer tx.Rollback()
		if err := persistFaces(ctx, tx, uid, mediaID, faces, 100); err != nil {
			t.Fatalf("persistFaces %s: %v", mediaID, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit: %v", err)
		}
	}
	emb := make([]float32, faceEmbeddingDimensions)
	emb[0] = 1
	face := Face{BoxX: 0.1, BoxY: 0.2, BoxW: 0.3, BoxH: 0.4, Score: 0.9, Embedding: emb}
	personIDFor := func(mediaID string) string {
		t.Helper()
		var id sql.NullString
		if err := tdb.QueryRow(ctx,
			`SELECT person_id FROM media_faces WHERE user_id = $1 AND media_id = $2 LIMIT 1`, uid, mediaID).Scan(&id); err != nil {
			t.Fatalf("person for %s: %v", mediaID, err)
		}
		return id.String
	}

	// A removed (manual, detached) face must stay detached across re-indexing.
	runFaces("m1", []Face{face})
	removedFrom := personIDFor("m1")
	if removedFrom == "" {
		t.Fatal("expected initial face to be assigned")
	}
	if _, err := tdb.Exec(ctx,
		`UPDATE media_faces SET person_id = NULL, manual = TRUE WHERE user_id = $1 AND media_id = 'm1'`, uid); err != nil {
		t.Fatalf("mark face removed: %v", err)
	}
	// RemovePersonMedia prunes the now-empty person in the same transaction.
	if _, err := tdb.Exec(ctx, `DELETE FROM people WHERE user_id = $1 AND id = $2`, uid, removedFrom); err != nil {
		t.Fatalf("delete empty person: %v", err)
	}
	runFaces("m1", []Face{face})
	if got := personIDFor("m1"); got != "" {
		t.Fatalf("removed face rejoined %s on re-index", got)
	}
	var manual bool
	if err := tdb.QueryRow(ctx,
		`SELECT manual FROM media_faces WHERE user_id = $1 AND media_id = 'm1' LIMIT 1`, uid).Scan(&manual); err != nil || !manual {
		t.Fatalf("re-indexed removed face manual=%v err=%v, want true", manual, err)
	}

	// A manually split face must stay in its new person even when the original
	// cluster is an equally good match.
	runFaces("m2", []Face{face})
	runFaces("m3", []Face{face})
	original := personIDFor("m2")
	if original == "" || personIDFor("m3") != original {
		t.Fatalf("m2=%s m3=%s, expected same person", original, personIDFor("m3"))
	}
	splitID := "split-person"
	if _, err := tdb.Exec(ctx,
		`INSERT INTO people (id, user_id, name, centroid, face_count, created_at, updated_at)
		 VALUES ($1, $2, '', $3, 1, 100, 100)`,
		splitID, uid, EncodeEmbedding(emb)); err != nil {
		t.Fatalf("insert split person: %v", err)
	}
	if _, err := tdb.Exec(ctx,
		`UPDATE media_faces SET person_id = $2, manual = TRUE WHERE user_id = $1 AND media_id = 'm2'`, uid, splitID); err != nil {
		t.Fatalf("mark face split: %v", err)
	}
	runFaces("m2", []Face{face})
	if got := personIDFor("m2"); got != splitID {
		t.Fatalf("split face moved to %s on re-index, want %s", got, splitID)
	}
}

func insertReclusterMedia(t *testing.T, tdb *db.TenantDB, uid string, ids ...string) {
	t.Helper()
	ctx := context.Background()
	for i, id := range ids {
		if _, err := tdb.Exec(ctx, `INSERT INTO media (id, user_id, title, file_path, mime_type, size, hash, created_at, updated_at)
			VALUES ($1, $2, $1, $3, 'image/jpeg', 100, $1, $4, $4)`, id, uid, id+".jpg", i+2); err != nil {
			t.Fatalf("insert media %s: %v", id, err)
		}
	}
}

func TestReclusterFacesRebuildsClustersAndCarriesNames(t *testing.T) {
	_, tdb, _, uid := setupAIDB(t)
	ctx := context.Background()
	insertReclusterMedia(t, tdb, uid, "m2", "m3", "m4")

	vec := func(dim int) []float32 {
		v := make([]float32, faceEmbeddingDimensions)
		v[dim] = 1
		return v
	}
	e0, e1 := vec(0), vec(1)
	insertPerson := func(id, name string, emb []float32, createdAt int64) {
		t.Helper()
		if _, err := tdb.Exec(ctx,
			`INSERT INTO people (id, user_id, name, centroid, face_count, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, 0, $5, $5)`,
			id, uid, name, EncodeEmbedding(emb), createdAt); err != nil {
			t.Fatalf("insert person %s: %v", id, err)
		}
	}
	insertFace := func(mediaID, personID string, emb []float32, manual bool) {
		t.Helper()
		if _, err := tdb.Exec(ctx,
			`INSERT INTO media_faces (id, media_id, user_id, person_id, bbox_x, bbox_y, bbox_w, bbox_h, score, embedding, manual, created_at)
			 VALUES ($1, $2, $3, $4, 0.1, 0.1, 0.3, 0.3, 0.9, $5, $6, 1)`,
			"face-"+mediaID, mediaID, uid, personID, EncodeEmbedding(emb), manual); err != nil {
			t.Fatalf("insert face %s: %v", mediaID, err)
		}
	}
	// Old clustering wrongly merged one e1 face into Alice's e0 cluster.
	insertPerson("old-alice", "Alice", e0, 1)
	insertPerson("old-bob", "Bob", e1, 2)
	insertFace("m1", "old-alice", e0, false)
	insertFace("m2", "old-alice", e0, false)
	insertFace("m3", "old-alice", e1, false)
	insertFace("m4", "old-bob", e1, false)

	tx, err := tdb.Begin(ctx)
	if err != nil {
		t.Fatalf("begin recluster: %v", err)
	}
	if err := ReclusterFaces(ctx, tx, uid, 200); err != nil {
		t.Fatalf("ReclusterFaces: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit recluster: %v", err)
	}

	rows, err := tdb.Query(ctx,
		`SELECT p.name, p.face_count, COUNT(f.id)::int
		 FROM people p LEFT JOIN media_faces f ON f.person_id = p.id AND f.user_id = p.user_id
		 WHERE p.user_id = $1 GROUP BY p.id, p.name, p.face_count ORDER BY p.name`, uid)
	if err != nil {
		t.Fatalf("query reclustered people: %v", err)
	}
	defer rows.Close()
	got := map[string][2]int{}
	for rows.Next() {
		var name string
		var count, actual int
		if err := rows.Scan(&name, &count, &actual); err != nil {
			t.Fatalf("scan reclustered person: %v", err)
		}
		got[name] = [2]int{count, actual}
	}
	if len(got) != 2 || got["Alice"] != [2]int{2, 2} || got["Bob"] != [2]int{2, 2} {
		t.Fatalf("reclustered people = %v, want Alice 2 and Bob 2", got)
	}
}

func TestReclusterFacesPreservesManualFaces(t *testing.T) {
	_, tdb, _, uid := setupAIDB(t)
	ctx := context.Background()
	insertReclusterMedia(t, tdb, uid, "m2", "m3", "m4", "m5")

	vec := func(dim int) []float32 {
		v := make([]float32, faceEmbeddingDimensions)
		v[dim] = 1
		return v
	}
	e0, e1 := vec(0), vec(1)
	for _, p := range []struct {
		id, name string
		emb      []float32
	}{{"alice", "Alice", e0}, {"bob", "Bob", e1}} {
		if _, err := tdb.Exec(ctx,
			`INSERT INTO people (id, user_id, name, centroid, face_count, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, 0, 1, 1)`,
			p.id, uid, p.name, EncodeEmbedding(p.emb)); err != nil {
			t.Fatalf("insert person %s: %v", p.id, err)
		}
	}
	insertFace := func(faceID, mediaID string, personID any, emb []float32, manual bool) {
		t.Helper()
		if _, err := tdb.Exec(ctx,
			`INSERT INTO media_faces (id, media_id, user_id, person_id, bbox_x, bbox_y, bbox_w, bbox_h, score, embedding, manual, created_at)
			 VALUES ($1, $2, $3, $4, 0.1, 0.1, 0.3, 0.3, 0.9, $5, $6, 1)`,
			faceID, mediaID, uid, personID, EncodeEmbedding(emb), manual); err != nil {
			t.Fatalf("insert face %s: %v", faceID, err)
		}
	}
	insertFace("f1", "m1", "alice", e0, true)  // manual seed for Alice
	insertFace("f2", "m2", "bob", e1, true)    // manual seed for Bob
	insertFace("f3", "m3", nil, e0, true)      // manually removed face stays detached
	insertFace("f4", "m4", "alice", e0, false) // should join Alice
	insertFace("f5", "m5", "alice", e1, false) // should move to Bob

	tx, err := tdb.Begin(ctx)
	if err != nil {
		t.Fatalf("begin recluster: %v", err)
	}
	if err := ReclusterFaces(ctx, tx, uid, 200); err != nil {
		t.Fatalf("ReclusterFaces: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit recluster: %v", err)
	}

	for faceID, want := range map[string]string{"f1": "alice", "f2": "bob", "f4": "alice", "f5": "bob"} {
		var pid sql.NullString
		if err := tdb.QueryRow(ctx, `SELECT person_id FROM media_faces WHERE id = $1`, faceID).Scan(&pid); err != nil {
			t.Fatalf("load %s: %v", faceID, err)
		}
		if pid.String != want {
			t.Fatalf("%s person = %q, want %q", faceID, pid.String, want)
		}
	}
	var detachedPID sql.NullString
	var detachedManual bool
	if err := tdb.QueryRow(ctx, `SELECT person_id, manual FROM media_faces WHERE id = 'f3'`).Scan(&detachedPID, &detachedManual); err != nil {
		t.Fatalf("load f3: %v", err)
	}
	if detachedPID.Valid || !detachedManual {
		t.Fatalf("f3 person=%v manual=%v, want detached manual", detachedPID, detachedManual)
	}
	var people int
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM people WHERE user_id = $1`, uid).Scan(&people); err != nil || people != 2 {
		t.Fatalf("people=%d err=%v, want 2", people, err)
	}
}
