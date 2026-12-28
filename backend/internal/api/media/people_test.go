package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/ltless/prism/internal/ai"
	"github.com/ltless/prism/internal/db"
)

func testVec(dim int) []float32 {
	v := make([]float32, 512)
	v[dim] = 1
	return v
}

func insertPerson(t *testing.T, tdb *db.TenantDB, userID, id, name string, emb []float32, count int, createdAt int64) {
	t.Helper()
	if _, err := tdb.Exec(context.Background(),
		`INSERT INTO people (id, user_id, name, centroid, face_count, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $6)`,
		id, userID, name, ai.EncodeEmbedding(emb), count, createdAt); err != nil {
		t.Fatalf("insert person %s: %v", id, err)
	}
}

func insertFace(t *testing.T, tdb *db.TenantDB, userID, id, mediaID, personID string, score float32, emb []float32) {
	t.Helper()
	var pid any
	if personID != "" {
		pid = personID
	}
	if _, err := tdb.Exec(context.Background(),
		`INSERT INTO media_faces (id, media_id, user_id, person_id, bbox_x, bbox_y, bbox_w, bbox_h, score, embedding, created_at)
		 VALUES ($1, $2, $3, $4, 0.2, 0.2, 0.4, 0.4, $5, $6, 1000)`,
		id, mediaID, userID, pid, score, ai.EncodeEmbedding(emb)); err != nil {
		t.Fatalf("insert face %s: %v", id, err)
	}
}

func createPeopleTestMedia(t *testing.T, svc *Service, hash, title string) *MediaItem {
	t.Helper()
	item, dup, err := svc.Create(context.Background(), "test-user", "", hash+".jpg", title, "image/jpeg", hash, 100, nil, nil, nil, nil, nil, nil)
	if err != nil || dup {
		t.Fatalf("create media %s: dup=%v err=%v", title, dup, err)
	}
	return item
}

func TestService_PeopleListAndGetPersonVisibility(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	photo1 := createPeopleTestMedia(t, svc, "p1", "Photo 1")
	photo2 := createPeopleTestMedia(t, svc, "p2", "Photo 2")
	trashed := createPeopleTestMedia(t, svc, "p3", "Trashed")
	vaulted := createPeopleTestMedia(t, svc, "p4", "Vaulted")
	if err := svc.Update(ctx, "test-user", trashed.ID, map[string]interface{}{"is_trash": true}); err != nil {
		t.Fatalf("trash media: %v", err)
	}
	if err := svc.Update(ctx, "test-user", vaulted.ID, map[string]interface{}{"is_vault": true}); err != nil {
		t.Fatalf("vault media: %v", err)
	}

	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()

	insertPerson(t, tdb, "test-user", "alice", "Alice", testVec(0), 2, 1)
	insertFace(t, tdb, "test-user", "face-a1", photo1.ID, "alice", 0.9, testVec(0))
	insertFace(t, tdb, "test-user", "face-a2", photo2.ID, "alice", 0.8, testVec(0))

	insertPerson(t, tdb, "test-user", "bob", "", testVec(1), 1, 2)
	insertFace(t, tdb, "test-user", "face-b1", trashed.ID, "bob", 0.95, testVec(1))

	insertPerson(t, tdb, "test-user", "carol", "Carol", testVec(2), 1, 3)
	insertFace(t, tdb, "test-user", "face-c1", vaulted.ID, "carol", 0.9, testVec(2))

	// A ghost person with no faces must never be listed.
	insertPerson(t, tdb, "test-user", "ghost", "Ghost", testVec(3), 0, 0)

	locked, err := svc.ListPeople(ctx, "test-user", false)
	if err != nil {
		t.Fatalf("ListPeople locked: %v", err)
	}
	if locked.Total != 1 || len(locked.Items) != 1 {
		t.Fatalf("locked people = %+v, want only Alice", locked)
	}
	alice := locked.Items[0]
	if alice.ID != "alice" || alice.Name != "Alice" || alice.FaceCount != 2 || alice.PhotoCount != 2 {
		t.Fatalf("unexpected Alice summary: %+v", alice)
	}
	if alice.CoverFaceID == nil || *alice.CoverFaceID != "face-a1" {
		t.Fatalf("cover face = %v, want face-a1", alice.CoverFaceID)
	}

	unlocked, err := svc.ListPeople(ctx, "test-user", true)
	if err != nil {
		t.Fatalf("ListPeople unlocked: %v", err)
	}
	if unlocked.Total != 2 || len(unlocked.Items) != 2 {
		t.Fatalf("unlocked people = %+v, want Alice and Carol", unlocked)
	}
	if unlocked.Items[0].ID != "alice" || unlocked.Items[1].ID != "carol" {
		t.Fatalf("unexpected order: %+v", unlocked.Items)
	}

	detail, err := svc.GetPerson(ctx, "test-user", "alice", false)
	if err != nil {
		t.Fatalf("GetPerson alice: %v", err)
	}
	if detail.Name != "Alice" || detail.FaceCount != 2 || detail.PhotoCount != 2 || detail.Total != 2 {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	ids := map[string]bool{}
	for _, it := range detail.Items {
		ids[it.ID] = true
	}
	if !ids[photo1.ID] || !ids[photo2.ID] {
		t.Fatalf("detail items = %v, want both photos", ids)
	}

	if _, err := svc.GetPerson(ctx, "test-user", "carol", false); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("locked vault person err = %v, want ErrPersonNotFound", err)
	}
	carolDetail, err := svc.GetPerson(ctx, "test-user", "carol", true)
	if err != nil {
		t.Fatalf("unlocked vault person: %v", err)
	}
	if len(carolDetail.Items) != 1 || carolDetail.Items[0].ID != vaulted.ID {
		t.Fatalf("carol items = %+v", carolDetail.Items)
	}
	for _, id := range []string{"bob", "ghost", "missing"} {
		if _, err := svc.GetPerson(ctx, "test-user", id, true); !errors.Is(err, ErrPersonNotFound) {
			t.Fatalf("GetPerson %s err = %v, want ErrPersonNotFound", id, err)
		}
	}
}

func TestService_PeoplePagination(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()

	const totalPeople = 5
	for i := 0; i < totalPeople; i++ {
		m := createPeopleTestMedia(t, svc, "pg"+string(rune('a'+i)), "Photo")
		pid := "person-" + string(rune('a'+i))
		insertPerson(t, tdb, "test-user", pid, "", testVec(i), 1, int64(i+1))
		insertFace(t, tdb, "test-user", "pf"+string(rune('a'+i)), m.ID, pid, 0.9, testVec(i))
	}

	page1, err := svc.ListPeoplePaged(ctx, "test-user", false, 1, 2)
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	if page1.Total != totalPeople || len(page1.Items) != 2 || !page1.HasMore || page1.Page != 1 || page1.Limit != 2 {
		t.Fatalf("page1 = %+v", page1)
	}
	page3, err := svc.ListPeoplePaged(ctx, "test-user", false, 3, 2)
	if err != nil {
		t.Fatalf("page3: %v", err)
	}
	if page3.Total != totalPeople || len(page3.Items) != 1 || page3.HasMore {
		t.Fatalf("page3 = %+v", page3)
	}
	// Out-of-range page keeps total but has no items.
	page9, err := svc.ListPeoplePaged(ctx, "test-user", false, 9, 2)
	if err != nil {
		t.Fatalf("page9: %v", err)
	}
	if page9.Total != totalPeople || len(page9.Items) != 0 || page9.HasMore {
		t.Fatalf("page9 = %+v", page9)
	}

	// Person detail pagination: 5 photos, 2 per page.
	person := page1.Items[0]
	for i := 0; i < 4; i++ {
		m := createPeopleTestMedia(t, svc, "pd"+string(rune('a'+i)), "Photo")
		insertFace(t, tdb, "test-user", "pdf"+string(rune('a'+i)), m.ID, person.ID, 0.8, testVec(0))
	}
	detail1, err := svc.GetPersonPaged(ctx, "test-user", person.ID, false, 1, 2)
	if err != nil {
		t.Fatalf("detail page1: %v", err)
	}
	if detail1.Total != 5 || len(detail1.Items) != 2 || !detail1.HasMore || detail1.Page != 1 || detail1.Limit != 2 {
		t.Fatalf("detail1 = %+v", detail1)
	}
	detail3, err := svc.GetPersonPaged(ctx, "test-user", person.ID, false, 3, 2)
	if err != nil {
		t.Fatalf("detail page3: %v", err)
	}
	if detail3.Total != 5 || len(detail3.Items) != 1 || detail3.HasMore {
		t.Fatalf("detail3 = %+v", detail3)
	}
}

func TestHandler_PeoplePaginationParams(t *testing.T) {
	e, h, token, _ := setupMediaHandler(t)
	registerPeopleRoutes(e, h)
	ctx := context.Background()

	tdb, err := h.svc.pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	for i := 0; i < 3; i++ {
		m := createPeopleTestMedia(t, h.svc, "hp"+string(rune('a'+i)), "Photo")
		pid := "hp-" + string(rune('a'+i))
		insertPerson(t, tdb, "test-user", pid, "", testVec(i), 1, int64(i+1))
		insertFace(t, tdb, "test-user", "hf"+string(rune('a'+i)), m.ID, pid, 0.9, testVec(i))
	}

	rec := testRequest(e, "GET", "/api/v1/people?page=1&limit=2", token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list page1 = %d: %s", rec.Code, rec.Body.String())
	}
	var list PeopleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if list.Total != 3 || len(list.Items) != 2 || !list.HasMore {
		t.Fatalf("list = %+v", list)
	}

	rec = testRequest(e, "GET", "/api/v1/people?page=2&limit=2", token, "", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list page2: %v", err)
	}
	if list.Total != 3 || len(list.Items) != 1 || list.HasMore {
		t.Fatalf("list page2 = %+v", list)
	}

	rec = testRequest(e, "GET", "/api/v1/people/"+list.Items[0].ID+"?page=1&limit=1", token, "", "")
	var detail PersonDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if rec.Code != http.StatusOK || detail.Total != 1 || len(detail.Items) != 1 || detail.HasMore {
		t.Fatalf("detail = %+v", detail)
	}
}

func TestService_RenamePersonValidation(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	insertPerson(t, tdb, "test-user", "p1", "Old", testVec(0), 0, 1)

	if err := svc.RenamePerson(ctx, "test-user", "p1", "  Alice \n"); err != nil {
		t.Fatalf("RenamePerson: %v", err)
	}
	var name string
	if err := tdb.QueryRow(ctx, `SELECT name FROM people WHERE id = 'p1'`).Scan(&name); err != nil {
		t.Fatalf("load name: %v", err)
	}
	if name != "Alice" {
		t.Fatalf("name = %q, want Alice", name)
	}

	if err := svc.RenamePerson(ctx, "test-user", "p1", ""); err != nil {
		t.Fatalf("clear name: %v", err)
	}
	if err := tdb.QueryRow(ctx, `SELECT name FROM people WHERE id = 'p1'`).Scan(&name); err != nil {
		t.Fatalf("reload name: %v", err)
	}
	if name != "" {
		t.Fatalf("cleared name = %q, want empty", name)
	}

	if err := svc.RenamePerson(ctx, "test-user", "p1", strings.Repeat("a", maxPersonNameLen+1)); !errors.Is(err, ErrInvalidPersonName) {
		t.Fatalf("long name err = %v, want ErrInvalidPersonName", err)
	}
	if err := svc.RenamePerson(ctx, "test-user", "missing", "X"); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("missing rename err = %v, want ErrPersonNotFound", err)
	}
}

func TestService_MergePeopleRecomputesStatsAndCarriesName(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	m1 := createPeopleTestMedia(t, svc, "m1", "One")
	m2 := createPeopleTestMedia(t, svc, "m2", "Two")
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()

	insertPerson(t, tdb, "test-user", "p1", "Alice", testVec(0), 1, 1)
	insertPerson(t, tdb, "test-user", "p2", "Bob", testVec(1), 2, 2)
	insertFace(t, tdb, "test-user", "f1", m1.ID, "p1", 0.9, testVec(0))
	insertFace(t, tdb, "test-user", "f2", m2.ID, "p2", 0.9, testVec(1))
	insertFace(t, tdb, "test-user", "f3", m1.ID, "p2", 0.8, testVec(1))

	if err := svc.MergePeople(ctx, "test-user", "p2", "p1"); err != nil {
		t.Fatalf("MergePeople: %v", err)
	}
	var name string
	var count int
	var raw []byte
	if err := tdb.QueryRow(ctx, `SELECT name, face_count, centroid FROM people WHERE id = 'p1'`).Scan(&name, &count, &raw); err != nil {
		t.Fatalf("load target: %v", err)
	}
	if name != "Alice" || count != 3 {
		t.Fatalf("target name=%q count=%d, want Alice/3", name, count)
	}
	centroid, err := ai.DecodeEmbedding(raw)
	if err != nil {
		t.Fatalf("decode centroid: %v", err)
	}
	if math.Abs(float64(centroid[0])-1/math.Sqrt(5)) > 1e-4 || math.Abs(float64(centroid[1])-2/math.Sqrt(5)) > 1e-4 {
		t.Fatalf("merged centroid = [%v, %v], want [1/sqrt5, 2/sqrt5]", centroid[0], centroid[1])
	}
	var sourceCount, remaining int
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM people WHERE id = 'p2'`).Scan(&sourceCount); err != nil {
		t.Fatalf("count source: %v", err)
	}
	if sourceCount != 0 {
		t.Fatal("source person should be deleted")
	}
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM media_faces WHERE person_id = 'p1'`).Scan(&remaining); err != nil {
		t.Fatalf("count target faces: %v", err)
	}
	if remaining != 3 {
		t.Fatalf("target faces = %d, want 3", remaining)
	}

	// A named source merged into an unnamed target carries its name over.
	insertPerson(t, tdb, "test-user", "p3", "", testVec(2), 1, 3)
	insertPerson(t, tdb, "test-user", "p4", "Dana", testVec(2), 1, 4)
	insertFace(t, tdb, "test-user", "f4", m2.ID, "p3", 0.7, testVec(2))
	insertFace(t, tdb, "test-user", "f5", m2.ID, "p4", 0.7, testVec(2))
	if err := svc.MergePeople(ctx, "test-user", "p4", "p3"); err != nil {
		t.Fatalf("MergePeople name carry: %v", err)
	}
	if err := tdb.QueryRow(ctx, `SELECT name FROM people WHERE id = 'p3'`).Scan(&name); err != nil {
		t.Fatalf("load carried name: %v", err)
	}
	if name != "Dana" {
		t.Fatalf("carried name = %q, want Dana", name)
	}

	if err := svc.MergePeople(ctx, "test-user", "p1", "p1"); err == nil {
		t.Fatal("merging a person into itself should fail")
	}
	if err := svc.MergePeople(ctx, "test-user", "missing", "p1"); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("missing source err = %v, want ErrPersonNotFound", err)
	}
	if err := svc.MergePeople(ctx, "test-user", "p1", "missing"); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("missing target err = %v, want ErrPersonNotFound", err)
	}
}

func TestService_DeletePersonDetachesFaces(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()
	m1 := createPeopleTestMedia(t, svc, "del1", "One")
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()

	insertPerson(t, tdb, "test-user", "p1", "Alice", testVec(0), 1, 1)
	insertFace(t, tdb, "test-user", "f1", m1.ID, "p1", 0.9, testVec(0))

	if err := svc.DeletePerson(ctx, "test-user", "p1"); err != nil {
		t.Fatalf("DeletePerson: %v", err)
	}
	var people int
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM people WHERE id = 'p1'`).Scan(&people); err != nil {
		t.Fatalf("count people: %v", err)
	}
	if people != 0 {
		t.Fatal("person should be deleted")
	}
	var faceCount, attached int
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*), COUNT(person_id) FROM media_faces WHERE id = 'f1'`).Scan(&faceCount, &attached); err != nil {
		t.Fatalf("load detached face: %v", err)
	}
	if faceCount != 1 || attached != 0 {
		t.Fatalf("face count=%d attached=%d, want 1/0 (face kept, detached)", faceCount, attached)
	}
	if err := svc.DeletePerson(ctx, "test-user", "p1"); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("second delete err = %v, want ErrPersonNotFound", err)
	}
}

func TestService_SplitAndRemovePersonMedia(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()
	m1 := createPeopleTestMedia(t, svc, "sp1", "One")
	m2 := createPeopleTestMedia(t, svc, "sp2", "Two")
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()

	insertPerson(t, tdb, "test-user", "p1", "Alice", testVec(0), 2, 1)
	insertFace(t, tdb, "test-user", "f1", m1.ID, "p1", 0.9, testVec(0))
	insertFace(t, tdb, "test-user", "f2", m2.ID, "p1", 0.8, testVec(0))

	if _, err := svc.SplitPersonMedia(ctx, "test-user", "missing", m1.ID); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("split missing person err = %v, want ErrPersonNotFound", err)
	}
	res, err := svc.SplitPersonMedia(ctx, "test-user", "p1", m1.ID)
	if err != nil {
		t.Fatalf("SplitPersonMedia: %v", err)
	}
	if res.PersonID == "" || res.PersonID == "p1" || res.SourceDeleted {
		t.Fatalf("unexpected split result: %+v", res)
	}
	var manual bool
	var pid string
	if err := tdb.QueryRow(ctx, `SELECT person_id, manual FROM media_faces WHERE id = 'f1'`).Scan(&pid, &manual); err != nil {
		t.Fatalf("load split face: %v", err)
	}
	if pid != res.PersonID || !manual {
		t.Fatalf("split face person=%q manual=%v, want %q/true", pid, manual, res.PersonID)
	}
	var p1Count, newCount int
	if err := tdb.QueryRow(ctx, `SELECT face_count FROM people WHERE id = 'p1'`).Scan(&p1Count); err != nil {
		t.Fatalf("load source count: %v", err)
	}
	if err := tdb.QueryRow(ctx, `SELECT face_count FROM people WHERE id = $1`, res.PersonID).Scan(&newCount); err != nil {
		t.Fatalf("load split count: %v", err)
	}
	if p1Count != 1 || newCount != 1 {
		t.Fatalf("counts p1=%d split=%d, want 1/1", p1Count, newCount)
	}

	// Splitting a media item the person has no faces in is a 404.
	if _, err := svc.SplitPersonMedia(ctx, "test-user", res.PersonID, m2.ID); !errors.Is(err, ErrFaceNotFound) {
		t.Fatalf("split missing media err = %v, want ErrFaceNotFound", err)
	}

	sourceDeleted, err := svc.RemovePersonMedia(ctx, "test-user", "p1", m2.ID)
	if err != nil {
		t.Fatalf("RemovePersonMedia: %v", err)
	}
	if !sourceDeleted {
		t.Fatal("source person should be deleted after removing its last face")
	}
	if err := tdb.QueryRow(ctx, `SELECT manual FROM media_faces WHERE id = 'f2'`).Scan(&manual); err != nil || !manual {
		t.Fatalf("removed face manual=%v err=%v, want true", manual, err)
	}
	var attached int
	if err := tdb.QueryRow(ctx, `SELECT COUNT(person_id) FROM media_faces WHERE id = 'f2'`).Scan(&attached); err != nil || attached != 0 {
		t.Fatalf("removed face attached=%d err=%v, want detached", attached, err)
	}
	if _, err := svc.RemovePersonMedia(ctx, "test-user", "p1", m2.ID); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("remove from deleted person err = %v, want ErrPersonNotFound", err)
	}
	if _, err := svc.RemovePersonMedia(ctx, "test-user", res.PersonID, m2.ID); !errors.Is(err, ErrFaceNotFound) {
		t.Fatalf("remove missing face err = %v, want ErrFaceNotFound", err)
	}

	// Recluster preserves manual split and removed faces.
	if err := svc.ReclusterPeople(ctx, "test-user"); err != nil {
		t.Fatalf("ReclusterPeople: %v", err)
	}
	if err := tdb.QueryRow(ctx, `SELECT person_id, manual FROM media_faces WHERE id = 'f1'`).Scan(&pid, &manual); err != nil || pid != res.PersonID || !manual {
		t.Fatalf("recluster split face person=%q manual=%v err=%v", pid, manual, err)
	}
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM media_faces WHERE id = 'f2' AND person_id IS NULL AND manual = TRUE`).Scan(&attached); err != nil || attached != 1 {
		t.Fatalf("recluster removed face count=%d err=%v, want 1", attached, err)
	}
}

func TestService_GetFaceCropRecordRespectsVisibility(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()
	m1 := createPeopleTestMedia(t, svc, "crop1", "One")
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()

	insertPerson(t, tdb, "test-user", "p1", "", testVec(0), 1, 1)
	insertFace(t, tdb, "test-user", "f1", m1.ID, "p1", 0.9, testVec(0))

	rec, err := svc.GetFaceCropRecord(ctx, "test-user", "f1", false)
	if err != nil {
		t.Fatalf("GetFaceCropRecord: %v", err)
	}
	if rec.MediaID != m1.ID || rec.FilePath != "crop1.jpg" || rec.BBoxX != 0.2 || rec.BBoxW != 0.4 {
		t.Fatalf("unexpected record: %+v", rec)
	}
	if _, err := svc.GetFaceCropRecord(ctx, "test-user", "missing", false); !errors.Is(err, ErrFaceNotFound) {
		t.Fatalf("missing face err = %v, want ErrFaceNotFound", err)
	}

	if err := svc.Update(ctx, "test-user", m1.ID, map[string]interface{}{"is_trash": true}); err != nil {
		t.Fatalf("trash: %v", err)
	}
	if _, err := svc.GetFaceCropRecord(ctx, "test-user", "f1", true); !errors.Is(err, ErrFaceNotFound) {
		t.Fatalf("trashed face err = %v, want ErrFaceNotFound", err)
	}
	if err := svc.Update(ctx, "test-user", m1.ID, map[string]interface{}{"is_trash": false, "is_vault": true}); err != nil {
		t.Fatalf("vault: %v", err)
	}
	if _, err := svc.GetFaceCropRecord(ctx, "test-user", "f1", false); !errors.Is(err, ErrFaceNotFound) {
		t.Fatalf("locked vault face err = %v, want ErrFaceNotFound", err)
	}
	rec, err = svc.GetFaceCropRecord(ctx, "test-user", "f1", true)
	if err != nil || !rec.IsVault {
		t.Fatalf("unlocked vault face rec=%+v err=%v", rec, err)
	}
}

func registerPeopleRoutes(e *echo.Echo, h *Handler) {
	// Mirror router.go registration order to catch Echo route conflicts.
	e.GET("/api/v1/people", h.PeopleList)
	e.GET("/api/v1/people/:id", h.PersonGet)
	e.PATCH("/api/v1/people/:id", h.PersonRename)
	e.DELETE("/api/v1/people/:id", h.PersonDelete)
	e.POST("/api/v1/people/merge", h.PersonMerge)
	e.GET("/api/v1/people/:id/merge-candidates", h.PersonMergeCandidates)
	e.POST("/api/v1/people/:id/move-media", h.PersonMoveMedia)
	e.POST("/api/v1/people/recluster", h.PersonRecluster)
	e.POST("/api/v1/people/:id/split", h.PersonSplit)
	e.POST("/api/v1/people/:id/remove", h.PersonRemove)
	e.GET("/api/v1/people/faces/:faceId/crop", h.FaceCrop)
}

func TestHandler_PeopleCrudAndValidation(t *testing.T) {
	e, h, token, _ := setupMediaHandler(t)
	registerPeopleRoutes(e, h)
	ctx := context.Background()

	if rec := testRequest(e, "GET", "/api/v1/people", "", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized list = %d, want 401", rec.Code)
	}

	// Empty list encodes as an empty array, not null.
	rec := testRequest(e, "GET", "/api/v1/people", token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty list = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("expected empty items array, got %s", rec.Body.String())
	}

	m1 := createPeopleTestMedia(t, h.svc, "hm1", "One")
	m2 := createPeopleTestMedia(t, h.svc, "hm2", "Two")
	tdb, err := h.svc.pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	insertPerson(t, tdb, "test-user", "p1", "Alice", testVec(0), 2, 1)
	insertPerson(t, tdb, "test-user", "p2", "", testVec(1), 1, 2)
	insertFace(t, tdb, "test-user", "f1", m1.ID, "p1", 0.9, testVec(0))
	insertFace(t, tdb, "test-user", "f2", m2.ID, "p1", 0.8, testVec(0))
	insertFace(t, tdb, "test-user", "f3", m2.ID, "p2", 0.7, testVec(1))

	rec = testRequest(e, "GET", "/api/v1/people", token, "", "")
	var list PeopleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if list.Total != 2 || len(list.Items) != 2 {
		t.Fatalf("list = %+v", list)
	}

	rec = testRequest(e, "GET", "/api/v1/people/p1", token, "", "")
	var detail PersonDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if rec.Code != http.StatusOK || detail.ID != "p1" || len(detail.Items) != 2 || detail.Total != 2 {
		t.Fatalf("detail code=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := testRequest(e, "GET", "/api/v1/people/missing", token, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing detail = %d, want 404", rec.Code)
	}

	// Rename validation and success.
	if rec := testRequest(e, "PATCH", "/api/v1/people/p1", token, "", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("rename without name = %d, want 400", rec.Code)
	}
	if rec := testRequest(e, "PATCH", "/api/v1/people/p1", token, "", `{"name":"`+strings.Repeat("a", maxPersonNameLen+1)+`"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("rename too long = %d, want 400", rec.Code)
	}
	if rec := testRequest(e, "PATCH", "/api/v1/people/missing", token, "", `{"name":"X"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("rename missing = %d, want 404", rec.Code)
	}
	if rec := testRequest(e, "PATCH", "/api/v1/people/p1", token, "", `{"name":"  Alicia  "}`); rec.Code != http.StatusOK {
		t.Fatalf("rename = %d: %s", rec.Code, rec.Body.String())
	}
	var name string
	if err := tdb.QueryRow(ctx, `SELECT name FROM people WHERE id = 'p1'`).Scan(&name); err != nil || name != "Alicia" {
		t.Fatalf("renamed = %q err=%v", name, err)
	}

	// Merge validation and success.
	if rec := testRequest(e, "POST", "/api/v1/people/merge", token, "", `{"source_id":"p1","target_id":"p1"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("merge same ids = %d, want 400", rec.Code)
	}
	if rec := testRequest(e, "POST", "/api/v1/people/merge", token, "", `{"source_id":"missing","target_id":"p1"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("merge missing = %d, want 404", rec.Code)
	}
	rec = testRequest(e, "POST", "/api/v1/people/merge", token, "", `{"source_id":"p2","target_id":"p1"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"targetId":"p1"`) {
		t.Fatalf("merge = %d: %s", rec.Code, rec.Body.String())
	}
	rec = testRequest(e, "GET", "/api/v1/people/p1", token, "", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode merged detail: %v", err)
	}
	if detail.FaceCount != 3 || detail.PhotoCount != 2 {
		t.Fatalf("merged detail = %+v", detail)
	}

	// Delete.
	if rec := testRequest(e, "DELETE", "/api/v1/people/missing", token, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing = %d, want 404", rec.Code)
	}
	if rec := testRequest(e, "DELETE", "/api/v1/people/p1", token, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := testRequest(e, "DELETE", "/api/v1/people/p1", token, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete twice = %d, want 404", rec.Code)
	}
}

func TestHandler_PersonSplitRemoveAndRecluster(t *testing.T) {
	e, h, token, _ := setupMediaHandler(t)
	registerPeopleRoutes(e, h)
	ctx := context.Background()
	m1 := createPeopleTestMedia(t, h.svc, "hsp1", "One")
	m2 := createPeopleTestMedia(t, h.svc, "hsp2", "Two")
	tdb, err := h.svc.pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	insertPerson(t, tdb, "test-user", "p1", "Alice", testVec(0), 2, 1)
	insertFace(t, tdb, "test-user", "f1", m1.ID, "p1", 0.9, testVec(0))
	insertFace(t, tdb, "test-user", "f2", m2.ID, "p1", 0.8, testVec(0))

	if rec := testRequest(e, "POST", "/api/v1/people/p1/split", token, "", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("split without media = %d, want 400", rec.Code)
	}
	if rec := testRequest(e, "POST", "/api/v1/people/missing/split", token, "", `{"media_id":"`+m1.ID+`"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("split missing person = %d, want 404", rec.Code)
	}
	rec := testRequest(e, "POST", "/api/v1/people/p1/split", token, "", `{"media_id":"`+m1.ID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("split = %d: %s", rec.Code, rec.Body.String())
	}
	var splitResp struct {
		Success       bool   `json:"success"`
		PersonID      string `json:"personId"`
		SourceDeleted bool   `json:"sourceDeleted"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &splitResp); err != nil {
		t.Fatalf("decode split: %v", err)
	}
	if !splitResp.Success || splitResp.PersonID == "" || splitResp.SourceDeleted {
		t.Fatalf("unexpected split response: %+v", splitResp)
	}
	if rec := testRequest(e, "POST", "/api/v1/people/"+splitResp.PersonID+"/split", token, "", `{"media_id":"`+m2.ID+`"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("split media without faces = %d, want 404", rec.Code)
	}

	if rec := testRequest(e, "POST", "/api/v1/people/p1/remove", token, "", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("remove without media = %d, want 400", rec.Code)
	}
	rec = testRequest(e, "POST", "/api/v1/people/p1/remove", token, "", `{"media_id":"`+m2.ID+`"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sourceDeleted":true`) {
		t.Fatalf("remove = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := testRequest(e, "POST", "/api/v1/people/"+splitResp.PersonID+"/remove", token, "", `{"media_id":"`+m2.ID+`"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("remove missing face = %d, want 404", rec.Code)
	}

	rec = testRequest(e, "POST", "/api/v1/people/recluster", token, "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":true`) {
		t.Fatalf("recluster = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_FaceCrop(t *testing.T) {
	e, h, token, _ := setupMediaHandler(t)
	registerPeopleRoutes(e, h)
	ctx := context.Background()

	// Store a real encrypted JPEG so the handler can decrypt and crop it.
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 120, B: 80, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode fixture jpeg: %v", err)
	}
	filename, _, _, err := h.storage.SaveFileFromBytes("test-user", buf.Bytes(), "facefixture.jpg")
	if err != nil {
		t.Fatalf("save media: %v", err)
	}
	item, dup, err := h.svc.Create(ctx, "test-user", "", filename, "Face", "image/jpeg", "facefixture", int64(buf.Len()), intPtr(400), intPtr(300), nil, nil, nil, nil)
	if err != nil || dup {
		t.Fatalf("create media: dup=%v err=%v", dup, err)
	}
	tdb, err := h.svc.pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	insertPerson(t, tdb, "test-user", "p1", "", testVec(0), 1, 1)
	insertFace(t, tdb, "test-user", "f1", item.ID, "p1", 0.9, testVec(0))

	if rec := testRequest(e, "GET", "/api/v1/people/faces/missing/crop", token, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing crop = %d, want 404", rec.Code)
	}
	rec := testRequest(e, "GET", "/api/v1/people/faces/f1/crop", token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("crop = %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("crop content-type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "max-age") {
		t.Fatalf("crop cache-control = %q", cc)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("crop ETag is empty")
	}
	// A matching If-None-Match revalidates to 304 without re-rendering.
	req304 := httptest.NewRequest("GET", "/api/v1/people/faces/f1/crop", nil)
	req304.Header.Set("Authorization", "Bearer "+token)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	e.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("conditional crop = %d, want 304", rec304.Code)
	}
	if rec304.Body.Len() != 0 {
		t.Fatalf("304 body must be empty, got %d bytes", rec304.Body.Len())
	}
	// A stale validator still gets the full image.
	reqMismatch := httptest.NewRequest("GET", "/api/v1/people/faces/f1/crop", nil)
	reqMismatch.Header.Set("Authorization", "Bearer "+token)
	reqMismatch.Header.Set("If-None-Match", `"stale"`)
	recMismatch := httptest.NewRecorder()
	e.ServeHTTP(recMismatch, reqMismatch)
	if recMismatch.Code != http.StatusOK {
		t.Fatalf("stale If-None-Match crop = %d, want 200", recMismatch.Code)
	}
	cropped, err := jpeg.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("decode crop: %v", err)
	}
	if b := cropped.Bounds(); b.Dx() != 256 || b.Dy() != 256 {
		t.Fatalf("crop dimensions = %dx%d, want 256x256", b.Dx(), b.Dy())
	}

	// Trash hides the face crop.
	if err := h.svc.Update(ctx, "test-user", item.ID, map[string]interface{}{"is_trash": true}); err != nil {
		t.Fatalf("trash: %v", err)
	}
	if rec := testRequest(e, "GET", "/api/v1/people/faces/f1/crop", token, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("trashed crop = %d, want 404", rec.Code)
	}
	// Vault media stays hidden until the vault token is supplied.
	if err := h.svc.Update(ctx, "test-user", item.ID, map[string]interface{}{"is_trash": false, "is_vault": true}); err != nil {
		t.Fatalf("vault: %v", err)
	}
	if rec := testRequest(e, "GET", "/api/v1/people/faces/f1/crop", token, "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("locked vault crop = %d, want 404", rec.Code)
	}
	// A cached validator must not bypass vault lock: visibility is checked
	// before If-None-Match.
	reqLocked := httptest.NewRequest("GET", "/api/v1/people/faces/f1/crop", nil)
	reqLocked.Header.Set("Authorization", "Bearer "+token)
	reqLocked.Header.Set("If-None-Match", etag)
	recLocked := httptest.NewRecorder()
	e.ServeHTTP(recLocked, reqLocked)
	if recLocked.Code != http.StatusNotFound {
		t.Fatalf("locked vault conditional crop = %d, want 404", recLocked.Code)
	}
	vaultTok, err := h.vaultMgr.Issue("test-user")
	if err != nil {
		t.Fatalf("issue vault token: %v", err)
	}
	req := httptest.NewRequest("GET", "/api/v1/people/faces/f1/crop", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Vault-Token", vaultTok)
	vrec := httptest.NewRecorder()
	e.ServeHTTP(vrec, req)
	if vrec.Code != http.StatusOK {
		t.Fatalf("unlocked vault crop = %d: %s", vrec.Code, vrec.Body.String())
	}
}

func TestServeLimiter_AcquireWaitsAndRespectsContext(t *testing.T) {
	l := newServeLimiter(1)
	if err := l.acquire(context.Background(), "u1"); err != nil {
		t.Fatalf("first acquire: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := l.acquire(ctx, "u1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("saturated acquire err = %v, want DeadlineExceeded", err)
	}

	acquired := make(chan error, 1)
	go func() {
		acquired <- l.acquire(context.Background(), "u1")
	}()
	select {
	case err := <-acquired:
		t.Fatalf("acquire returned early: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	l.release("u1")
	if err := <-acquired; err != nil {
		t.Fatalf("waiter acquire: %v", err)
	}
	l.release("u1")
}

func TestRenderFaceCropJPEGClampsEdges(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 120, 80))
	rec := &FaceCropRecord{BBoxX: 0, BBoxY: 0, BBoxW: 0.05, BBoxH: 0.05}
	data, err := renderFaceCropJPEG(img, rec, 128)
	if err != nil {
		t.Fatalf("renderFaceCropJPEG: %v", err)
	}
	out, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode rendered crop: %v", err)
	}
	if b := out.Bounds(); b.Dx() != 128 || b.Dy() != 128 {
		t.Fatalf("rendered crop = %dx%d, want 128x128", b.Dx(), b.Dy())
	}
}

func TestService_MergeCandidatesRanksAndFilters(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	m1 := createPeopleTestMedia(t, svc, "mc1", "One")
	m2 := createPeopleTestMedia(t, svc, "mc2", "Two")
	m3 := createPeopleTestMedia(t, svc, "mc3", "Three")
	vaulted := createPeopleTestMedia(t, svc, "mc4", "Vaulted")
	if err := svc.Update(ctx, "test-user", vaulted.ID, map[string]interface{}{"is_vault": true}); err != nil {
		t.Fatalf("vault media: %v", err)
	}
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()

	base := testVec(0)
	closeVec := make([]float32, 512)
	closeVec[0] = 0.9
	closeVec[1] = float32(math.Sqrt(1 - 0.81))
	far := testVec(2)

	insertPerson(t, tdb, "test-user", "src", "Source", base, 1, 1)
	insertPerson(t, tdb, "test-user", "near", "Near", closeVec, 1, 2)
	insertPerson(t, tdb, "test-user", "far", "Far", far, 1, 3)
	insertPerson(t, tdb, "test-user", "vault", "Vault", base, 1, 4)
	insertFace(t, tdb, "test-user", "mcf1", m1.ID, "src", 0.9, base)
	insertFace(t, tdb, "test-user", "mcf2", m2.ID, "near", 0.9, closeVec)
	insertFace(t, tdb, "test-user", "mcf3", m3.ID, "far", 0.9, far)
	insertFace(t, tdb, "test-user", "mcf4", vaulted.ID, "vault", 0.9, base)

	items, err := svc.MergeCandidates(ctx, "test-user", "src", false, 10)
	if err != nil {
		t.Fatalf("MergeCandidates: %v", err)
	}
	if len(items) != 2 || items[0].ID != "near" || items[1].ID != "far" {
		t.Fatalf("candidates = %+v, want near then far (vault hidden, source excluded)", items)
	}
	if items[0].Similarity < 0.89 || items[0].Similarity > 0.91 || !items[0].ClusterMatch {
		t.Fatalf("near candidate = %+v, want ~0.9 and cluster match", items[0])
	}
	if items[1].Similarity > 0.01 || items[1].ClusterMatch {
		t.Fatalf("far candidate = %+v, want ~0 and no cluster match", items[1])
	}

	// Unlocked vault people are included; tied similarity keeps photo order.
	unlocked, err := svc.MergeCandidates(ctx, "test-user", "src", true, 10)
	if err != nil {
		t.Fatalf("MergeCandidates unlocked: %v", err)
	}
	if len(unlocked) != 3 {
		t.Fatalf("unlocked candidates = %+v, want 3", unlocked)
	}
	if _, err := svc.MergeCandidates(ctx, "test-user", "missing", false, 10); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("missing candidates err = %v, want ErrPersonNotFound", err)
	}
}

func TestService_MovePersonMedia(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	m1 := createPeopleTestMedia(t, svc, "mv1", "One")
	m2 := createPeopleTestMedia(t, svc, "mv2", "Two")
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	insertPerson(t, tdb, "test-user", "p1", "Alice", testVec(0), 2, 1)
	insertPerson(t, tdb, "test-user", "p2", "Bob", testVec(1), 1, 2)
	insertFace(t, tdb, "test-user", "mf1", m1.ID, "p1", 0.9, testVec(0))
	insertFace(t, tdb, "test-user", "mf2", m2.ID, "p1", 0.8, testVec(0))
	insertFace(t, tdb, "test-user", "mf3", m2.ID, "p2", 0.9, testVec(1))

	deleted, err := svc.MovePersonMedia(ctx, "test-user", "p1", m1.ID, "p2")
	if err != nil || deleted {
		t.Fatalf("MovePersonMedia = deleted %v err %v, want moved with source kept", deleted, err)
	}
	var sourceFaces, targetFaces int
	var manual bool
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM media_faces WHERE person_id = 'p1'`).Scan(&sourceFaces); err != nil {
		t.Fatalf("count source faces: %v", err)
	}
	if err := tdb.QueryRow(ctx, `SELECT COUNT(*) FROM media_faces WHERE person_id = 'p2'`).Scan(&targetFaces); err != nil {
		t.Fatalf("count target faces: %v", err)
	}
	if err := tdb.QueryRow(ctx, `SELECT manual FROM media_faces WHERE id = 'mf1'`).Scan(&manual); err != nil {
		t.Fatalf("load moved face: %v", err)
	}
	if sourceFaces != 1 || targetFaces != 2 || !manual {
		t.Fatalf("after move: source=%d target=%d manual=%v, want 1, 2, true", sourceFaces, targetFaces, manual)
	}
	var count int
	if err := tdb.QueryRow(ctx, `SELECT face_count FROM people WHERE id = 'p2'`).Scan(&count); err != nil {
		t.Fatalf("load target count: %v", err)
	}
	if count != 2 {
		t.Fatalf("target face_count = %d, want 2", count)
	}

	// Moving p1's last face removes the empty source person.
	deleted, err = svc.MovePersonMedia(ctx, "test-user", "p1", m2.ID, "p2")
	if err != nil || !deleted {
		t.Fatalf("second move = deleted %v err %v, want source deleted", deleted, err)
	}
	if _, err := svc.MovePersonMedia(ctx, "test-user", "p2", m1.ID, "p2"); !errors.Is(err, ErrFaceNotFound) {
		t.Fatalf("same person move err = %v, want ErrFaceNotFound", err)
	}
	if _, err := svc.MovePersonMedia(ctx, "test-user", "p2", "missing-media", "p1"); !errors.Is(err, ErrPersonNotFound) {
		t.Fatalf("missing target err = %v, want ErrPersonNotFound", err)
	}
}

func TestHandler_PersonMoveMediaAndCandidates(t *testing.T) {
	e, h, token, _ := setupMediaHandler(t)
	registerPeopleRoutes(e, h)
	ctx := context.Background()

	m1 := createPeopleTestMedia(t, h.svc, "hmc1", "One")
	m2 := createPeopleTestMedia(t, h.svc, "hmc2", "Two")
	tdb, err := h.svc.pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	insertPerson(t, tdb, "test-user", "p1", "Alice", testVec(0), 1, 1)
	insertPerson(t, tdb, "test-user", "p2", "Bob", testVec(1), 1, 2)
	insertFace(t, tdb, "test-user", "hmf1", m1.ID, "p1", 0.9, testVec(0))
	insertFace(t, tdb, "test-user", "hmf2", m2.ID, "p2", 0.9, testVec(1))

	rec := testRequest(e, "GET", "/api/v1/people/p1/merge-candidates", token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates = %d: %s", rec.Code, rec.Body.String())
	}
	var candidates struct {
		Items []MergeCandidate `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &candidates); err != nil {
		t.Fatalf("decode candidates: %v", err)
	}
	if len(candidates.Items) != 1 || candidates.Items[0].ID != "p2" {
		t.Fatalf("candidates = %+v", candidates.Items)
	}
	rec = testRequest(e, "GET", "/api/v1/people/missing/merge-candidates", token, "", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing candidates = %d, want 404", rec.Code)
	}

	body := `{"media_id":"` + m1.ID + `","target_id":"p2"}`
	rec = testRequest(e, "POST", "/api/v1/people/p1/move-media", token, "application/json", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("move media = %d: %s", rec.Code, rec.Body.String())
	}
	var moved struct {
		Success       bool   `json:"success"`
		SourceDeleted bool   `json:"sourceDeleted"`
		TargetID      string `json:"targetId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &moved); err != nil {
		t.Fatalf("decode move: %v", err)
	}
	if !moved.Success || !moved.SourceDeleted || moved.TargetID != "p2" {
		t.Fatalf("move response = %+v", moved)
	}
	rec = testRequest(e, "POST", "/api/v1/people/p2/move-media", token, "application/json", `{"media_id":"x","target_id":"p2"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("same target move = %d, want 400", rec.Code)
	}
}
