package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ltless/prism/internal/ai"
	"github.com/ltless/prism/internal/db"
	"github.com/ltless/prism/internal/dbtest"
)

func setupTenantDB(t *testing.T) *db.TenantPool {
	t.Helper()
	sqlDB := dbtest.NewDB(t)

	// Insert a user for FK constraints
	_, err := sqlDB.Exec("INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"test-user", "testuser", "hash", "admin")
	if err != nil {
		t.Fatalf("insert test user: %v", err)
	}

	return db.NewTenantPool(sqlDB)
}

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }

// Tenant connections must be returned to the pool after every request: a lost
// Close would pin a connection forever and exhaust the pool under load.
func TestService_List_ReturnsTenantConnectionsToPool(t *testing.T) {
	sqlDB := dbtest.NewDB(t)
	_, err := sqlDB.Exec("INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"test-user", "testuser", "hash", "admin")
	if err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	pool := db.NewTenantPool(sqlDB)
	svc := NewService(pool, nil)

	before := sqlDB.Stats().InUse
	for i := 0; i < 50; i++ {
		if _, err := svc.List(context.Background(), "test-user", nil, false, false, false, false, "", 1, 50); err != nil {
			t.Fatalf("list %d: %v", i, err)
		}
	}
	after := sqlDB.Stats().InUse
	if after > before {
		t.Fatalf("tenant connections leaked: InUse before=%d after=%d", before, after)
	}
}

func TestService_List_Empty(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	resp, err := svc.List(context.Background(), "test-user", nil, false, false, false, false, "", 1, 50)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(resp.Items) != 0 {
		t.Fatalf("expected 0 items, got %d", len(resp.Items))
	}
	if resp.Total != 0 {
		t.Fatalf("expected total 0, got %d", resp.Total)
	}
}

func TestService_CreateAndList(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	item, dup, err := svc.Create(context.Background(), "test-user", "", "test.jpg", "Test Image", "image/jpeg", "abc123", 1024, intPtr(100), intPtr(200), nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if dup {
		t.Fatal("expected not duplicate")
	}
	if item.Title != "Test Image" {
		t.Fatalf("expected 'Test Image', got '%s'", item.Title)
	}

	resp, err := svc.List(context.Background(), "test-user", nil, false, false, false, false, "", 1, 50)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(resp.Items))
	}
	if resp.Total != 1 {
		t.Fatalf("expected total 1, got %d", resp.Total)
	}
}

func TestService_Create_DuplicateHash(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	_, dup, err := svc.Create(context.Background(), "test-user", "", "a.jpg", "A", "image/jpeg", "samehash", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	if dup {
		t.Fatal("first insert should not be duplicate")
	}

	_, dup, err = svc.Create(context.Background(), "test-user", "", "b.jpg", "B", "image/jpeg", "samehash", 200, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("second create: %v", err)
	}
	if !dup {
		t.Fatal("second insert with same hash should be duplicate")
	}
}

func TestService_List_WithTrashFilter(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	item, _, err := svc.Create(context.Background(), "test-user", "", "test.jpg", "Test", "image/jpeg", "hash1", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Update to trash — PG boolean uses true/false
	err = svc.Update(context.Background(), "test-user", item.ID, map[string]interface{}{"is_trash": true})
	if err != nil {
		t.Fatalf("Update to trash: %v", err)
	}

	// List non-trashed
	resp, err := svc.List(context.Background(), "test-user", nil, false, false, false, false, "", 1, 50)
	if err != nil {
		t.Fatalf("List non-trashed: %v", err)
	}
	if len(resp.Items) != 0 {
		t.Fatalf("expected 0 non-trashed items, got %d", len(resp.Items))
	}

	// List trashed
	resp, err = svc.List(context.Background(), "test-user", nil, false, true, false, false, "", 1, 50)
	if err != nil {
		t.Fatalf("List trashed: %v", err)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("expected 1 trashed item, got %d", len(resp.Items))
	}
}

func TestService_List_VaultTrashCombinations(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)

	mk := func(title, hash string) *MediaItem {
		t.Helper()
		item, dup, err := svc.Create(context.Background(), "test-user", "", "f_"+hash+".jpg", title, "image/jpeg", hash, 100, nil, nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		if dup {
			t.Fatalf("create %s: unexpected duplicate", title)
		}
		return item
	}

	plain := mk("plain", "h-plain")
	trashed := mk("trashed", "h-trash")
	vaulted := mk("vaulted", "h-vault")
	vaultTrashed := mk("vault-trashed", "h-vault-trash")
	favorited := mk("favorited", "h-fav")

	set := func(id string, updates map[string]interface{}) {
		t.Helper()
		if err := svc.Update(context.Background(), "test-user", id, updates); err != nil {
			t.Fatalf("update %s: %v", id, err)
		}
	}
	set(trashed.ID, map[string]interface{}{"is_trash": true})
	set(vaulted.ID, map[string]interface{}{"is_vault": true})
	set(vaultTrashed.ID, map[string]interface{}{"is_vault": true, "is_trash": true})
	set(favorited.ID, map[string]interface{}{"is_favorite": true})

	ids := func(resp *ListResponse) map[string]bool {
		out := make(map[string]bool, len(resp.Items))
		for _, it := range resp.Items {
			out[it.ID] = true
		}
		return out
	}

	assertSet := func(desc string, got map[string]bool, want ...*MediaItem) {
		t.Helper()
		wantSet := make(map[string]bool, len(want))
		for _, it := range want {
			wantSet[it.ID] = true
		}
		if len(got) != len(wantSet) {
			t.Fatalf("%s: got %d items, want %d (got %v)", desc, len(got), len(wantSet), got)
		}
		for id := range wantSet {
			if !got[id] {
				t.Fatalf("%s: missing item %s", desc, id)
			}
		}
	}

	cases := []struct {
		name             string
		favorites, trash bool
		vault            bool
		want             []*MediaItem
	}{
		{"default", false, false, false, []*MediaItem{plain, favorited}},
		{"trash", false, true, false, []*MediaItem{trashed}},
		{"vault", false, false, true, []*MediaItem{vaulted}},
		{"vault+trash", false, true, true, []*MediaItem{vaultTrashed}},
		{"favorites", true, false, false, []*MediaItem{favorited}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := svc.List(context.Background(), "test-user", nil, tc.favorites, tc.trash, tc.vault, false, "", 1, 50)
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			assertSet(tc.name, ids(resp), tc.want...)
		})
	}
}

func TestService_Get_Found(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	created, _, err := svc.Create(context.Background(), "test-user", "", "test.jpg", "Test", "image/jpeg", "hash1", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := svc.Get(context.Background(), "test-user", created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ID != created.ID {
		t.Fatalf("expected id %s, got %s", created.ID, got.ID)
	}
	if got.Title != "Test" {
		t.Fatalf("expected 'Test', got '%s'", got.Title)
	}
}

func TestService_Get_NotFound(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	_, err := svc.Get(context.Background(), "test-user", "nonexistent-id")
	if err == nil {
		t.Fatal("expected error for nonexistent media")
	}
}

func TestService_Update_Whitelist(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	item, _, err := svc.Create(context.Background(), "test-user", "", "test.jpg", "Original", "image/jpeg", "hash1", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Allowed field
	err = svc.Update(context.Background(), "test-user", item.ID, map[string]interface{}{"title": "Updated"})
	if err != nil {
		t.Fatalf("Update title: %v", err)
	}
	got, _ := svc.Get(context.Background(), "test-user", item.ID)
	if got.Title != "Updated" {
		t.Fatalf("expected 'Updated', got '%s'", got.Title)
	}

	// Disallowed field (should be silently ignored)
	err = svc.Update(context.Background(), "test-user", item.ID, map[string]interface{}{"file_path": "evil.jpg"})
	if err != nil {
		t.Fatalf("Update file_path: %v", err)
	}
	got, _ = svc.Get(context.Background(), "test-user", item.ID)
	if got.FilePath != "test.jpg" {
		t.Fatalf("expected file_path 'test.jpg', got '%s'", got.FilePath)
	}
}

func TestService_Delete(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	item, _, err := svc.Create(context.Background(), "test-user", "", "test.jpg", "Test", "image/jpeg", "hash1", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	deleted, err := svc.Delete(context.Background(), "test-user", item.ID)
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if deleted.ID != item.ID {
		t.Fatalf("expected id %s, got %s", item.ID, deleted.ID)
	}

	_, err = svc.Get(context.Background(), "test-user", item.ID)
	if err == nil {
		t.Fatal("expected error after delete")
	}
}

func TestService_BulkMove(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)

	// Create a folder first — PG needs user_id
	tdb, err := pool.Get(context.Background(), "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	_, err = tdb.Exec(context.Background(), "INSERT INTO folders (id, user_id, name, created_at, updated_at) VALUES ($1, $2, $3, $4, $5)",
		"folder-1", "test-user", "Test Folder", 1000, 1000)
	if err != nil {
		t.Fatalf("insert folder: %v", err)
	}

	a, _, _ := svc.Create(context.Background(), "test-user", "", "a.jpg", "A", "image/jpeg", "h1", 100, nil, nil, nil, nil, nil, nil)
	b, _, _ := svc.Create(context.Background(), "test-user", "", "b.jpg", "B", "image/jpeg", "h2", 100, nil, nil, nil, nil, nil, nil)

	fid := "folder-1"
	err = svc.BulkMove(context.Background(), "test-user", []string{a.ID, b.ID}, &fid)
	if err != nil {
		t.Fatalf("BulkMove: %v", err)
	}

	gotA, _ := svc.Get(context.Background(), "test-user", a.ID)
	if gotA.FolderID == nil || *gotA.FolderID != "folder-1" {
		t.Fatal("expected A in folder-1")
	}
	gotB, _ := svc.Get(context.Background(), "test-user", b.ID)
	if gotB.FolderID == nil || *gotB.FolderID != "folder-1" {
		t.Fatal("expected B in folder-1")
	}
}

func TestService_BulkSetField_RejectsUnknownField(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)

	// A column from user input must never reach the query. The closed
	// bulkField type makes this a compile-time guarantee for callers; the
	// switch stays as a runtime safety net.
	err := svc.BulkSetField(context.Background(), "test-user", []string{"asdf"}, bulkField("password_hash"), true)
	if err == nil {
		t.Fatal("expected error for arbitrary column name")
	}
	if !strings.Contains(err.Error(), "invalid bulk field") {
		t.Fatalf("expected invalid bulk field error, got: %v", err)
	}
}

func TestService_List_Search(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	svc.Create(context.Background(), "test-user", "", "cat.jpg", "Cute Cat", "image/jpeg", "h1", 100, nil, nil, nil, nil, nil, nil)
	svc.Create(context.Background(), "test-user", "", "dog.jpg", "Happy Dog", "image/jpeg", "h2", 100, nil, nil, nil, nil, nil, nil)

	resp, err := svc.List(context.Background(), "test-user", nil, false, false, false, false, "cat", 1, 50)
	if err != nil {
		t.Fatalf("List search: %v", err)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("expected 1 result for 'cat', got %d", len(resp.Items))
	}
}

func TestService_List_SearchWildcardEscaped(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	svc.Create(context.Background(), "test-user", "", "a.jpg", "100% Done", "image/jpeg", "h1", 100, nil, nil, nil, nil, nil, nil)
	svc.Create(context.Background(), "test-user", "", "b.jpg", "50% Done", "image/jpeg", "h2", 100, nil, nil, nil, nil, nil, nil)
	svc.Create(context.Background(), "test-user", "", "c.jpg", "Plain", "image/jpeg", "h3", 100, nil, nil, nil, nil, nil, nil)

	// Searching for "%" should ONLY match literal percent, not all rows
	resp, err := svc.List(context.Background(), "test-user", nil, false, false, false, false, "%", 1, 50)
	if err != nil {
		t.Fatalf("List search wildcard: %v", err)
	}
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 results (titles containing literal '%%'), got %d", len(resp.Items))
	}

	// Searching for "_" should ONLY match literal underscore, not single-char wildcard
	svc.Create(context.Background(), "test-user", "", "d.jpg", "Hello_World", "image/jpeg", "h4", 100, nil, nil, nil, nil, nil, nil)
	resp, err = svc.List(context.Background(), "test-user", nil, false, false, false, false, "_", 1, 50)
	if err != nil {
		t.Fatalf("List search underscore: %v", err)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("expected 1 result (title with literal '_'), got %d", len(resp.Items))
	}
}

func TestService_List_Pagination(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	for i := 0; i < 10; i++ {
		title := fmt.Sprintf("Item %d", i)
		svc.Create(context.Background(), "test-user", "", fmt.Sprintf("%d.jpg", i), title, "image/jpeg", fmt.Sprintf("h%d", i), 100, nil, nil, nil, nil, nil, nil)
	}

	// page 1 with limit 3 → first 3 items
	resp, err := svc.List(context.Background(), "test-user", nil, false, false, false, false, "", 1, 3)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(resp.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(resp.Items))
	}
	if resp.Total != 10 {
		t.Fatalf("expected total 10, got %d", resp.Total)
	}

	// page 4 with limit 3 → last item
	resp, err = svc.List(context.Background(), "test-user", nil, false, false, false, false, "", 4, 3)
	if err != nil {
		t.Fatalf("List page 4: %v", err)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("expected 1 item on page 4, got %d", len(resp.Items))
	}

	// page 0 / limit 0 → defaults (page 1, limit 100) → all 10
	resp, err = svc.List(context.Background(), "test-user", nil, false, false, false, false, "", 0, 0)
	if err != nil {
		t.Fatalf("List defaults: %v", err)
	}
	if len(resp.Items) != 10 {
		t.Fatalf("expected 10 items with defaults, got %d", len(resp.Items))
	}
}

func TestService_SanitizeTitle(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Hello World", "Hello World"},
		// No HTML escaping: React escapes on render, so entities here would
		// show up literally ("Tom &amp; Jerry") in the UI.
		{"<script>alert(1)</script>", "<script>alert(1)</script>"},
		{"Foo & Bar", "Foo & Bar"},
		{"\"quote\" 'test'", "\"quote\" 'test'"},
		{"  padded title  ", "padded title"},
		{"bad\x00\x1f\x7fchars", "badchars"},
	}
	for _, tt := range tests {
		got := sanitizeTitle(tt.input)
		if got != tt.expected {
			t.Fatalf("sanitizeTitle(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

func TestService_SanitizeTitle_Applied(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	item, _, err := svc.Create(context.Background(), "test-user", "", "x.jpg", "<script>alert(1)</script>", "image/jpeg", "h1", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if item.Title != "<script>alert(1)</script>" {
		t.Fatalf("expected raw (unescaped) title, got: %s", item.Title)
	}
}

// Regression: the library (root) view must show only unfiled media — a photo
// moved into a folder disappears from the library, not stays in both places.
func TestService_GetDashboard_RootViewExcludesFiledMedia(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)

	unfiled, _, err := svc.Create(context.Background(), "test-user", "", "unfiled.jpg", "Unfiled", "image/jpeg", "h-unfiled", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("create unfiled: %v", err)
	}
	tdb, err := pool.Get(context.Background(), "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	if _, err := tdb.Exec(context.Background(), `INSERT INTO folders (id, user_id, name) VALUES ($1, $2, $3)`, "folder-1", "test-user", "Folder One"); err != nil {
		t.Fatalf("insert folder: %v", err)
	}
	filed, _, err := svc.Create(context.Background(), "test-user", "folder-1", "filed.jpg", "Filed", "image/jpeg", "h-filed", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("create filed: %v", err)
	}
	_ = unfiled

	// Root view: empty-string folder id means folder_id IS NULL.
	root := strPtr("")
	resp, err := svc.GetDashboard(context.Background(), "test-user", DashboardParams{FolderID: root})
	if err != nil {
		t.Fatalf("GetDashboard root: %v", err)
	}
	if resp.Total != 1 {
		t.Fatalf("root view: expected 1 unfiled item, got %d", resp.Total)
	}
	for _, it := range resp.Items {
		if it.ID == filed.ID {
			t.Fatal("root view leaked a filed media item")
		}
	}

	// Folder view still returns the filed item.
	folder := "folder-1"
	resp, err = svc.GetDashboard(context.Background(), "test-user", DashboardParams{FolderID: &folder})
	if err != nil {
		t.Fatalf("GetDashboard folder: %v", err)
	}
	if resp.Total != 1 || resp.Items[0].ID != filed.ID {
		t.Fatalf("folder view: expected the filed item, got %+v", resp.Items)
	}
}

// Regression: Search used to ignore Page/Limit and return the whole library.
func TestService_Search_Pagination(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	for i := 0; i < 5; i++ {
		svc.Create(context.Background(), "test-user", "", fmt.Sprintf("%d.jpg", i), fmt.Sprintf("Item %d", i), "image/jpeg", fmt.Sprintf("h%d", i), 100, nil, nil, nil, nil, nil, nil)
	}

	// limit 2 on page 1 → 2 items, total 5
	resp, err := svc.Search(context.Background(), "test-user", SearchParams{Query: "Item", Page: 1, Limit: 2})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 items with limit 2, got %d", len(resp.Items))
	}

	// default limit (unset) must clamp to 100, not unbounded
	resp, err = svc.Search(context.Background(), "test-user", SearchParams{Query: "Item"})
	if err != nil {
		t.Fatalf("Search defaults: %v", err)
	}
	if len(resp.Items) != 5 {
		t.Fatalf("expected 5 items with default limit, got %d", len(resp.Items))
	}
}

// Name matches the title only. Describe also matches words stored in metadata.
func TestService_Search_NameOnlySkipsMetadata(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	svc.Create(ctx, "test-user", "", "a.jpg", "sunset", "image/jpeg", "ha", 100, nil, nil, nil, nil, nil, nil)
	meta := `{"tags":["lighthouse"]}`
	svc.Create(ctx, "test-user", "", "b.jpg", "untitled", "image/jpeg", "hb", 100, nil, nil, nil, &meta, nil, nil)

	byName, err := svc.Search(ctx, "test-user", SearchParams{Query: "lighthouse", NameOnly: true})
	if err != nil {
		t.Fatalf("name search: %v", err)
	}
	if byName.Total != 0 {
		t.Fatalf("name search matched metadata, total %d", byName.Total)
	}

	described, err := svc.Search(ctx, "test-user", SearchParams{Query: "lighthouse"})
	if err != nil {
		t.Fatalf("describe search: %v", err)
	}
	if described.Total != 1 || described.Items[0].FilePath != "b.jpg" {
		t.Fatalf("describe search: got %+v", described.Items)
	}
}

func TestService_Search_DateFieldCapturedVsUploaded(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	// captured 2020-07-01, uploaded now
	oldCapture := int64(1593561600000)
	svc.Create(ctx, "test-user", "", "old-capture.jpg", "Photo", "image/jpeg", "dc1", 100, nil, nil, &oldCapture, nil, nil, nil)
	// captured 2025-01-01, uploaded now
	newCapture := int64(1735689600000)
	svc.Create(ctx, "test-user", "", "new-capture.jpg", "Photo", "image/jpeg", "dc2", 100, nil, nil, &newCapture, nil, nil, nil)

	from := int64(1590969600000) // 2020-06-01
	to := int64(1609459200000)   // 2021-01-01

	captured, err := svc.Search(ctx, "test-user", SearchParams{Query: "Photo", DateFrom: &from, DateTo: &to})
	if err != nil {
		t.Fatalf("captured search: %v", err)
	}
	if captured.Total != 1 || captured.Items[0].FilePath != "old-capture.jpg" {
		t.Fatalf("captured range: got total=%d items=%+v", captured.Total, captured.Items)
	}

	uploaded, err := svc.Search(ctx, "test-user", SearchParams{
		Query: "Photo", DateFrom: &from, DateTo: &to, DateField: "uploaded",
	})
	if err != nil {
		t.Fatalf("uploaded search: %v", err)
	}
	if uploaded.Total != 0 {
		t.Fatalf("uploaded range should exclude recently uploaded rows, got %d", uploaded.Total)
	}

	// A row with created_at stored in epoch seconds should match the uploaded
	// range after normalization.
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant: %v", err)
	}
	if _, err := tdb.Exec(ctx,
		`UPDATE media SET created_at = $1 WHERE user_id = 'test-user' AND file_path = 'old-capture.jpg'`,
		time.Date(2020, 8, 1, 0, 0, 0, 0, time.UTC).Unix()); err != nil {
		t.Fatalf("set created_at: %v", err)
	}
	tdb.Close()

	uploaded, err = svc.Search(ctx, "test-user", SearchParams{
		Query: "Photo", DateFrom: &from, DateTo: &to, DateField: "uploaded",
	})
	if err != nil {
		t.Fatalf("uploaded search after update: %v", err)
	}
	if uploaded.Total != 1 || uploaded.Items[0].FilePath != "old-capture.jpg" {
		t.Fatalf("uploaded range: got total=%d items=%+v", uploaded.Total, uploaded.Items)
	}
}

// Regression: GetDashboard used to SELECT the whole library with no LIMIT.
func TestService_GetDashboard_Pagination(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	for i := 0; i < 5; i++ {
		svc.Create(context.Background(), "test-user", "", fmt.Sprintf("%d.jpg", i), fmt.Sprintf("Item %d", i), "image/jpeg", fmt.Sprintf("hd%d", i), 100, nil, nil, nil, nil, nil, nil)
	}

	resp, err := svc.GetDashboard(context.Background(), "test-user", DashboardParams{Limit: 2, Page: 1})
	if err != nil {
		t.Fatalf("GetDashboard: %v", err)
	}
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 items with limit 2, got %d", len(resp.Items))
	}
	if resp.Total != 5 {
		t.Fatalf("expected total 5, got %d", resp.Total)
	}
}

func TestService_GetDashboard_TimelineOrderAndBuckets(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	janA := time.Date(2024, 1, 10, 12, 0, 0, 0, time.UTC).Unix()
	febA := time.Date(2024, 2, 2, 12, 0, 0, 0, time.UTC).Unix()
	// 2024-01-31T18:00Z is 2024-02-01 01:00 in Asia/Jakarta.
	edge := time.Date(2024, 1, 31, 18, 0, 0, 0, time.UTC).Unix()
	// Uploads pass epoch milliseconds via EXIF; upload path uses seconds.
	msCaptured := time.Date(2024, 2, 15, 12, 0, 0, 0, time.UTC).UnixMilli()

	for i, it := range []struct {
		path     string
		hash     string
		captured *int64
	}{
		{"jan.jpg", "tl-jan", &janA},
		{"feb.jpg", "tl-feb", &febA},
		{"edge.jpg", "tl-edge", &edge},
		{"ms.jpg", "tl-ms", &msCaptured},
	} {
		if _, _, err := svc.Create(ctx, "test-user", "", it.path, it.path, "image/jpeg", it.hash, 100, nil, nil, it.captured, nil, nil, nil); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	// Upload-only item: effective date falls back to created_at.
	if _, _, err := svc.Create(ctx, "test-user", "", "upload.jpg", "upload.jpg", "image/jpeg", "tl-upload", 100, nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatalf("create upload-only: %v", err)
	}
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	uploadMs := time.Date(2024, 3, 5, 12, 0, 0, 0, time.UTC).UnixMilli()
	if _, err := tdb.Exec(ctx, `UPDATE media SET created_at = $1 WHERE file_path = 'upload.jpg'`, uploadMs); err != nil {
		t.Fatalf("age upload-only item: %v", err)
	}

	resp, err := svc.GetDashboard(ctx, "test-user", DashboardParams{Sort: "timeline", Timezone: "UTC", Limit: 10, Page: 1})
	if err != nil {
		t.Fatalf("GetDashboard timeline: %v", err)
	}
	wantOrder := []string{"upload.jpg", "ms.jpg", "feb.jpg", "edge.jpg", "jan.jpg"}
	if len(resp.Items) != len(wantOrder) {
		t.Fatalf("expected %d items, got %d", len(wantOrder), len(resp.Items))
	}
	for i, want := range wantOrder {
		if resp.Items[i].FilePath != want {
			t.Fatalf("timeline order[%d] = %s, want %s", i, resp.Items[i].FilePath, want)
		}
	}
	wantUTC := []TimelineBucket{{2024, 3, 1}, {2024, 2, 2}, {2024, 1, 2}}
	assertBuckets(t, resp.Timeline, wantUTC)

	// The same instant buckets differently in a non-UTC zone.
	jakarta, err := svc.GetDashboard(ctx, "test-user", DashboardParams{Sort: "timeline", Timezone: "Asia/Jakarta", Limit: 10, Page: 1})
	if err != nil {
		t.Fatalf("GetDashboard Jakarta: %v", err)
	}
	assertBuckets(t, jakarta.Timeline, []TimelineBucket{{2024, 3, 1}, {2024, 2, 3}, {2024, 1, 1}})

	// Unknown zones must not fail the request; fall back to UTC.
	bogus, err := svc.GetDashboard(ctx, "test-user", DashboardParams{Sort: "timeline", Timezone: "Mars/Olympus", Limit: 10, Page: 1})
	if err != nil {
		t.Fatalf("GetDashboard unknown tz: %v", err)
	}
	assertBuckets(t, bogus.Timeline, wantUTC)

	// summary=true returns only the buckets (no item payload).
	summary, err := svc.GetDashboard(ctx, "test-user", DashboardParams{Sort: "timeline", SummaryOnly: true, Timezone: "UTC"})
	if err != nil {
		t.Fatalf("GetDashboard summary: %v", err)
	}
	if len(summary.Items) != 0 || summary.Total != 0 {
		t.Fatalf("summary should skip items, got items=%d total=%d", len(summary.Items), summary.Total)
	}
	assertBuckets(t, summary.Timeline, wantUTC)
}

func assertBuckets(t *testing.T, got, want []TimelineBucket) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("buckets = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("bucket[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestService_GetDashboard_AllFolders(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	if _, err := tdb.Exec(ctx, `INSERT INTO folders (id, user_id, name) VALUES ($1, $2, $3)`, "folder-tl", "test-user", "Trips"); err != nil {
		t.Fatalf("insert folder: %v", err)
	}
	if _, _, err := svc.Create(ctx, "test-user", "", "inbox.jpg", "Inbox", "image/jpeg", "tl-inbox", 100, nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatalf("create inbox: %v", err)
	}
	if _, _, err := svc.Create(ctx, "test-user", "folder-tl", "filed.jpg", "Filed", "image/jpeg", "tl-filed", 100, nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatalf("create filed: %v", err)
	}

	root := ""
	inboxOnly, err := svc.GetDashboard(ctx, "test-user", DashboardParams{FolderID: &root, Limit: 10, Page: 1})
	if err != nil {
		t.Fatalf("GetDashboard inbox: %v", err)
	}
	if inboxOnly.Total != 1 {
		t.Fatalf("inbox view expected 1 item, got %d", inboxOnly.Total)
	}

	all, err := svc.GetDashboard(ctx, "test-user", DashboardParams{FolderID: &root, AllFolders: true, Sort: "timeline", Limit: 10, Page: 1})
	if err != nil {
		t.Fatalf("GetDashboard all folders: %v", err)
	}
	if all.Total != 2 || len(all.Items) != 2 {
		t.Fatalf("all-folders timeline expected 2 items, got total=%d items=%d", all.Total, len(all.Items))
	}
}

// Regression: buildEditorMetadata used to silently drop the user's stored
// metadata when the stored JSON was corrupt.
func TestBuildEditorMetadata_CorruptExisting(t *testing.T) {
	corrupt := "{not valid json"
	if _, err := buildEditorMetadata(&corrupt, nil); err == nil {
		t.Fatal("expected error for corrupt existing metadata")
	}

	good := `{"rating":5}`
	out, err := buildEditorMetadata(&good, []string{"#ffffff"})
	if err != nil {
		t.Fatalf("valid metadata: %v", err)
	}
	if out == "" || !strings.Contains(out, "rating") || !strings.Contains(out, "palette") {
		t.Fatalf("expected merged metadata, got %q", out)
	}
}

// F3: concurrent uploads for the same user must not collectively exceed the
// storage limit. The check and insert share a transaction serialized by an
// advisory lock, so exactly the number of files that fit under the limit land.
func TestService_CreateWithinQuota_ConcurrentRespectsLimit(t *testing.T) {
	sqlDB := dbtest.NewDB(t)
	if _, err := sqlDB.Exec(
		"INSERT INTO users (id, username, password_hash, role, storage_limit) VALUES ($1, $2, $3, $4, $5)",
		"quota-user", "quotauser", "hash", "admin", int64(1000)); err != nil {
		t.Fatalf("insert quota user: %v", err)
	}
	pool := db.NewTenantPool(sqlDB)
	svc := NewService(pool, nil)

	const workers = 10
	const fileSize = 200
	var wg sync.WaitGroup
	var created int64
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			item, dup, err := svc.CreateWithinQuota(context.Background(), "quota-user", "", fmt.Sprintf("f%d.jpg", i), "T", "image/jpeg", fmt.Sprintf("h%d", i), fileSize, nil, nil, nil, nil, nil, nil)
			if errors.Is(err, ErrQuotaExceeded) {
				return
			}
			if err != nil {
				t.Errorf("worker %d: %v", i, err)
				return
			}
			if !dup && item != nil {
				atomic.AddInt64(&created, 1)
			}
		}(i)
	}
	wg.Wait()

	tdb, err := pool.Get(context.Background(), "quota-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	var used int64
	if err := tdb.QueryRow(context.Background(), "SELECT COALESCE(SUM(size), 0) FROM media WHERE user_id = $1", "quota-user").Scan(&used); err != nil {
		t.Fatalf("sum usage: %v", err)
	}
	if used > 1000 {
		t.Fatalf("total usage %d exceeds limit 1000", used)
	}
	if created != 5 {
		t.Fatalf("expected exactly 5 uploads to fit under the limit, got %d", created)
	}
}

// F4: the embedded-items scan for duplicate detection must be capped and must
// only read items with a stored embedding (media_embeddings join).
func TestService_QueryEmbeddedItems_CappedAtLimit(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()

	const extra = 5
	for i := 0; i < maxEmbeddedItems+extra; i++ {
		item, _, err := svc.Create(ctx, "test-user", "", fmt.Sprintf("e%d.jpg", i), "E", "image/jpeg",
			fmt.Sprintf("he%d", i), 10, nil, nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
		insertTestEmbedding(t, tdb, "test-user", item.ID, []float32{1, 0})
	}
	// Rows without an embedding must be filtered by the query itself.
	for i := 0; i < 3; i++ {
		if _, _, err := svc.Create(ctx, "test-user", "", fmt.Sprintf("n%d.jpg", i), "N", "image/jpeg",
			fmt.Sprintf("hn%d", i), 10, nil, nil, nil, nil, nil, nil); err != nil {
			t.Fatalf("create no-meta %d: %v", i, err)
		}
	}

	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	withEmb, err := svc.queryEmbeddedItems(ctx, tdb, "test-user", false)
	if err != nil {
		t.Fatalf("queryEmbeddedItems: %v", err)
	}
	if len(withEmb) != maxEmbeddedItems {
		t.Fatalf("expected scan capped at %d, got %d", maxEmbeddedItems, len(withEmb))
	}
	if !strings.Contains(buf.String(), "capped") {
		t.Fatalf("expected cap warning to be logged, got: %q", buf.String())
	}
}

// F6: a storage_limit of 0 must mean "zero bytes allowed" — any upload is
// rejected — while NULL still means unlimited. Older code treated <=0 as
// unlimited, silently granting infinite storage to zero-limit accounts.
func TestService_CreateWithinQuota_ZeroAndNullLimits(t *testing.T) {
	sqlDB := dbtest.NewDB(t)
	if _, err := sqlDB.Exec(
		"INSERT INTO users (id, username, password_hash, role, storage_limit) VALUES ($1, $2, $3, $4, $5)",
		"zero-user", "zerouser", "hash", "admin", 0); err != nil {
		t.Fatalf("insert zero-limit user: %v", err)
	}
	if _, err := sqlDB.Exec(
		"INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"null-user", "nulluser", "hash", "admin"); err != nil {
		t.Fatalf("insert null-limit user: %v", err)
	}
	pool := db.NewTenantPool(sqlDB)
	svc := NewService(pool, nil)

	if _, _, err := svc.CreateWithinQuota(context.Background(), "zero-user", "", "z.jpg", "Z", "image/jpeg", "hz", 1, nil, nil, nil, nil, nil, nil); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("zero limit: expected ErrQuotaExceeded, got %v", err)
	}
	if _, _, err := svc.CreateWithinQuota(context.Background(), "null-user", "", "n.jpg", "N", "image/jpeg", "hn", 1, nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatalf("null limit (unlimited): unexpected error %v", err)
	}
}

// F9: smart-folder tag matching runs as an inline subquery — no unbounded ID
// list materialized in Go — and stays correct for large matches: the result
// is paged, totals match, untagged media never leaks in, pages don't overlap.
// Regression: the dashboard COUNT query and the inbox count discarded their
// Scan error, so a broken query silently left Total and the inbox badge at 0
// with nothing in the log. Assert the numbers, not just that nothing panics.
func TestService_GetDashboard_TotalAndInboxCount(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	for i := 0; i < 3; i++ {
		if _, _, err := svc.Create(context.Background(), "test-user", "", fmt.Sprintf("%d.jpg", i), fmt.Sprintf("Item %d", i),
			"image/jpeg", fmt.Sprintf("h-count-%d", i), 100, nil, nil, nil, nil, nil, nil); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	resp, err := svc.GetDashboard(context.Background(), "test-user", DashboardParams{Limit: 10, Page: 1})
	if err != nil {
		t.Fatalf("GetDashboard: %v", err)
	}
	if resp.Total != 3 {
		t.Fatalf("expected total 3, got %d", resp.Total)
	}
	if got := resp.FolderCounts["__inbox__"]; got != 3 {
		t.Fatalf("expected inbox count 3, got %d", got)
	}
}

// List(dedup=true) must dedupe by hash without ambiguous column references
// in its derived-table join and still page through the deduped set.
func TestService_List_Dedup(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	for i := 0; i < 3; i++ {
		hash := fmt.Sprintf("h-%d", i)
		if i == 2 {
			hash = "h-0"
		}
		if _, _, err := svc.Create(context.Background(), "test-user", "", fmt.Sprintf("l%d.jpg", i), "T", "image/jpeg", hash, 10, nil, nil, nil, nil, nil, nil); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	resp, err := svc.List(context.Background(), "test-user", nil, false, false, false, true, "", 1, 10)
	if err != nil {
		t.Fatalf("List dedup: %v", err)
	}
	if resp.Total != 2 || len(resp.Items) != 2 {
		t.Fatalf("expected 2 deduped items, got total=%d items=%d", resp.Total, len(resp.Items))
	}
}

// TestService_Create_DuplicateHash pins the assumption the dashboard dedup
// relies on: (user_id, hash) is unique, so at most one row per hash exists and
// the "earliest upload per hash" selection has nothing to choose between.
func TestService_GetDashboard_DedupKeepsSingleRowPerHash(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	for i := 0; i < 3; i++ {
		if _, _, err := svc.Create(context.Background(), "test-user", "", fmt.Sprintf("d%d.jpg", i), "Dup", "image/jpeg", "h-shared", 100, nil, nil, nil, nil, nil, nil); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	resp, err := svc.GetDashboard(context.Background(), "test-user", DashboardParams{Limit: 10, Page: 1})
	if err != nil {
		t.Fatalf("GetDashboard: %v", err)
	}
	if resp.Total != 1 || len(resp.Items) != 1 {
		t.Fatalf("expected a single deduped row for the shared hash, got total=%d items=%d", resp.Total, len(resp.Items))
	}

	// Repeated calls must be stable — same representative row every time.
	again, err := svc.GetDashboard(context.Background(), "test-user", DashboardParams{Limit: 10, Page: 1})
	if err != nil {
		t.Fatalf("GetDashboard repeat: %v", err)
	}
	if again.Items[0].ID != resp.Items[0].ID {
		t.Fatalf("dedup representative changed between calls: %s vs %s", resp.Items[0].ID, again.Items[0].ID)
	}
}

func TestService_GetDashboard_SmartFolderLargeMatch(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)

	const tagged = 30
	const untagged = 5
	for i := 0; i < tagged; i++ {
		if _, _, err := svc.Create(context.Background(), "test-user", "", fmt.Sprintf("t%d.jpg", i), "T", "image/jpeg",
			fmt.Sprintf("st%d", i), 10, nil, nil, nil, nil, nil, nil); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	for i := 0; i < untagged; i++ {
		if _, _, err := svc.Create(context.Background(), "test-user", "", fmt.Sprintf("u%d.jpg", i), "U", "image/jpeg",
			fmt.Sprintf("su%d", i), 10, nil, nil, nil, nil, nil, nil); err != nil {
			t.Fatalf("create untagged %d: %v", i, err)
		}
	}

	tdb, err := pool.Get(context.Background(), "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	// Tag the tagged set by real media id (media_tags.media_id is an FK to
	// media.id, not file_path).
	rows, err := tdb.Query(context.Background(), "SELECT id FROM media WHERE file_path LIKE 't%.jpg'")
	if err != nil {
		t.Fatalf("query ids: %v", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan id: %v", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != tagged {
		t.Fatalf("expected %d tagged ids, got %d", tagged, len(ids))
	}
	for _, id := range ids {
		if _, err := tdb.Exec(context.Background(),
			"INSERT INTO media_tags (media_id, user_id, tag, score, category) VALUES ($1, $2, $3, $4, $5)",
			id, "test-user", "nature", 0.9, "scene"); err != nil {
			t.Fatalf("tag %s: %v", id, err)
		}
	}

	page1, err := svc.GetDashboard(context.Background(), "test-user", DashboardParams{Categories: []string{"scene"}, MinScore: 0.5, Limit: 10, Page: 1})
	if err != nil {
		t.Fatalf("dashboard page 1: %v", err)
	}
	if page1.Total != tagged {
		t.Fatalf("expected total %d, got %d", tagged, page1.Total)
	}
	if len(page1.Items) != 10 {
		t.Fatalf("expected paged 10 items, got %d", len(page1.Items))
	}
	for _, it := range page1.Items {
		if !strings.HasPrefix(it.FilePath, "t") {
			t.Fatalf("untagged media %s leaked into smart folder result", it.FilePath)
		}
	}

	page2, err := svc.GetDashboard(context.Background(), "test-user", DashboardParams{Categories: []string{"scene"}, MinScore: 0.5, Limit: 10, Page: 2})
	if err != nil {
		t.Fatalf("dashboard page 2: %v", err)
	}
	seen := map[string]bool{}
	for _, it := range append(page1.Items, page2.Items...) {
		if seen[it.ID] {
			t.Fatalf("item %s appeared on both pages (pagination broken)", it.ID)
		}
		seen[it.ID] = true
	}
}

// F1: while the vault is locked, Search, Dashboard and Duplicates must all
// exclude vault items; with IncludeVault=true they must include them.
//
// Near-duplicate groups (the only kind that can form: (user_id, hash) is
// unique, so same-user exact-hash groups never materialize) are clustered by
// embedding similarity, so the vault item shares the cluster's embedding.
func TestService_IncludeVaultGates(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	mk := func(title, hash string) *MediaItem {
		it, _, err := svc.Create(ctx, "test-user", "", hash+".jpg", title, "image/jpeg", hash, 100, nil, nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		return it
	}
	far := mk("plain", "hz-far")
	simA := mk("sim-a", "hz-sima")
	simB := mk("sim-b", "hz-simb")
	vaulted := mk("sim-c", "hz-simc")
	if err := svc.Update(ctx, "test-user", vaulted.ID, map[string]interface{}{"is_vault": true}); err != nil {
		t.Fatalf("mark vault: %v", err)
	}

	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	insertTestEmbedding(t, tdb, "test-user", far.ID, []float32{0, 1})
	insertTestEmbedding(t, tdb, "test-user", simA.ID, []float32{1, 0})
	insertTestEmbedding(t, tdb, "test-user", simB.ID, []float32{1, 0})
	insertTestEmbedding(t, tdb, "test-user", vaulted.ID, []float32{1, 0})

	// Search: raw rows are 4; locked must return the 3 non-vault items.
	s, err := svc.Search(context.Background(), "test-user", SearchParams{Limit: 50})
	if err != nil {
		t.Fatalf("search locked: %v", err)
	}
	if s.Total != 3 {
		t.Fatalf("search locked: expected 3 items, got %d", s.Total)
	}
	su, err := svc.Search(context.Background(), "test-user", SearchParams{Limit: 50, IncludeVault: true})
	if err != nil {
		t.Fatalf("search unlocked: %v", err)
	}
	if su.Total != 4 {
		t.Fatalf("search unlocked: expected 4 items, got %d", su.Total)
	}

	// Dashboard uses the same dedup path.
	d, err := svc.GetDashboard(context.Background(), "test-user", DashboardParams{Limit: 50})
	if err != nil {
		t.Fatalf("dashboard locked: %v", err)
	}
	if d.Total != 3 {
		t.Fatalf("dashboard locked: expected 3 items, got %d", d.Total)
	}
	du, err := svc.GetDashboard(context.Background(), "test-user", DashboardParams{Limit: 50, IncludeVault: true})
	if err != nil {
		t.Fatalf("dashboard unlocked: %v", err)
	}
	if du.Total != 4 {
		t.Fatalf("dashboard unlocked: expected 4 items, got %d", du.Total)
	}

	// Duplicates: the near-duplicate cluster has 2 non-vault + 1 vault member.
	gd, err := svc.GetDuplicates(context.Background(), "test-user", false)
	if err != nil {
		t.Fatalf("duplicates locked: %v", err)
	}
	if len(gd.Groups) != 1 || len(gd.Groups[0].Items) != 2 {
		t.Fatalf("duplicates locked: expected one group of 2, got %d groups", len(gd.Groups))
	}
	gu, err := svc.GetDuplicates(context.Background(), "test-user", true)
	if err != nil {
		t.Fatalf("duplicates unlocked: %v", err)
	}
	if len(gu.Groups) != 1 || len(gu.Groups[0].Items) != 3 {
		t.Fatalf("duplicates unlocked: expected one group of 3, got %d groups", len(gu.Groups))
	}
}

func TestService_IsVaultHash_CacheAndInvalidation(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	item, _, err := svc.Create(ctx, "test-user", "", "vh1.jpg", "VH", "image/jpeg", "vh1", 10, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := svc.IsVaultHash(ctx, "test-user", "vh1")
	if err != nil || got {
		t.Fatalf("initial IsVaultHash = (%v, %v), want (false, nil)", got, err)
	}

	// Change the row behind the service's back; the cached answer should
	// still be served within the TTL.
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	if _, err := tdb.Exec(ctx, "UPDATE media SET is_vault = TRUE WHERE user_id = $1 AND id = $2", "test-user", item.ID); err != nil {
		t.Fatalf("direct update: %v", err)
	}
	tdb.Close()

	got, err = svc.IsVaultHash(ctx, "test-user", "vh1")
	if err != nil || got {
		t.Fatalf("cached IsVaultHash = (%v, %v), want (false, nil)", got, err)
	}

	// A service mutation invalidates the cache immediately.
	if err := svc.BulkSetField(ctx, "test-user", []string{item.ID}, FieldVault, true); err != nil {
		t.Fatalf("BulkSetField true: %v", err)
	}
	got, err = svc.IsVaultHash(ctx, "test-user", "vh1")
	if err != nil || !got {
		t.Fatalf("after vault update IsVaultHash = (%v, %v), want (true, nil)", got, err)
	}

	if err := svc.BulkSetField(ctx, "test-user", []string{item.ID}, FieldVault, false); err != nil {
		t.Fatalf("BulkSetField false: %v", err)
	}
	got, err = svc.IsVaultHash(ctx, "test-user", "vh1")
	if err != nil || got {
		t.Fatalf("after unvault IsVaultHash = (%v, %v), want (false, nil)", got, err)
	}

	// Expired entries are refreshed from the DB.
	svc.vaultMu.Lock()
	entry := svc.vaultCache["test-user\x00vh1"]
	entry.expiresAt = time.Now().Add(-time.Second)
	svc.vaultCache["test-user\x00vh1"] = entry
	svc.vaultMu.Unlock()
	tdb, _ = pool.Get(ctx, "test-user")
	if _, err := tdb.Exec(ctx, "UPDATE media SET is_vault = TRUE WHERE user_id = $1 AND id = $2", "test-user", item.ID); err != nil {
		t.Fatalf("direct update 2: %v", err)
	}
	tdb.Close()
	got, err = svc.IsVaultHash(ctx, "test-user", "vh1")
	if err != nil || !got {
		t.Fatalf("after expiry IsVaultHash = (%v, %v), want (true, nil)", got, err)
	}
}

func TestService_ItemTagsAttached(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	item, _, err := svc.Create(ctx, "test-user", "", "tagged.jpg", "Tagged", "image/jpeg", "ht1", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	for i := 0; i < maxListTags+2; i++ {
		if _, err := tdb.Exec(ctx,
			"INSERT INTO media_tags (media_id, user_id, tag, score, category) VALUES ($1, $2, $3, $4, $5)",
			item.ID, "test-user", fmt.Sprintf("tag-%02d", i), float32(i)/10, "general"); err != nil {
			tdb.Close()
			t.Fatalf("insert tag %d: %v", i, err)
		}
	}
	tdb.Close()

	got, err := svc.Get(ctx, "test-user", item.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(got.Tags) != maxListTags {
		t.Fatalf("expected %d tags, got %d", maxListTags, len(got.Tags))
	}
	for i := 1; i < len(got.Tags); i++ {
		if got.Tags[i].Score > got.Tags[i-1].Score {
			t.Fatalf("tags not sorted by score: %+v", got.Tags)
		}
	}
	if got.Tags[0].Tag != "tag-11" {
		t.Fatalf("expected highest score tag first, got %q", got.Tags[0].Tag)
	}

	list, err := svc.List(ctx, "test-user", nil, false, false, false, false, "", 1, 20)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list.Items) != 1 || len(list.Items[0].Tags) != maxListTags {
		t.Fatalf("list tags missing: %+v", list.Items)
	}
}

type fakeSemantic struct {
	available bool
	scores    map[string]float32
	err       error
	calls     int
	query     string
	cands     map[string]bool
}

func (f *fakeSemantic) Available() bool { return f.available }

func (f *fakeSemantic) RankSemantic(ctx context.Context, tdb *db.TenantDB, userID, query string, candidateIDs []string) ([]ai.ScoredID, error) {
	f.calls++
	f.query = query
	f.cands = make(map[string]bool, len(candidateIDs))
	for _, id := range candidateIDs {
		f.cands[id] = true
	}
	if f.err != nil {
		return nil, f.err
	}
	var hits []ai.ScoredID
	for _, id := range candidateIDs {
		if score, ok := f.scores[id]; ok {
			hits = append(hits, ai.ScoredID{ID: id, Score: score})
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	return hits, nil
}

func TestService_SearchSemanticRanksCandidatesAndFallsBack(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	a, _, err := svc.Create(ctx, "test-user", "", "a.jpg", "alpha", "image/jpeg", "hs-a", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("Create a: %v", err)
	}
	b, _, err := svc.Create(ctx, "test-user", "", "b.jpg", "beta", "image/jpeg", "hs-b", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("Create b: %v", err)
	}
	c, _, err := svc.Create(ctx, "test-user", "", "c.jpg", "gamma", "image/jpeg", "hs-c", 100, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("Create c: %v", err)
	}

	fs := &fakeSemantic{
		available: true,
		scores:    map[string]float32{a.ID: 0.30, b.ID: 0.285, c.ID: 0.10},
	}
	svc.SetSemanticSearcher(fs)

	resp, err := svc.Search(ctx, "test-user", SearchParams{Query: "a dog"})
	if err != nil {
		t.Fatalf("Search semantic: %v", err)
	}
	if fs.calls != 1 || fs.query != "a dog" {
		t.Fatalf("semantic searcher calls=%d query=%q", fs.calls, fs.query)
	}
	if resp.Total != 2 || len(resp.Items) != 2 {
		t.Fatalf("expected 2 semantic hits, got total=%d len=%d", resp.Total, len(resp.Items))
	}
	if resp.Items[0].ID != a.ID || resp.Items[1].ID != b.ID {
		t.Fatalf("unexpected order: %s, %s", resp.Items[0].ID, resp.Items[1].ID)
	}
	if fs.cands[c.ID] != true {
		t.Fatalf("expected item c among candidates")
	}

	// Name-only mode must skip semantic ranking and use title matching.
	byName, err := svc.Search(ctx, "test-user", SearchParams{Query: "alpha", NameOnly: true})
	if err != nil {
		t.Fatalf("Search name: %v", err)
	}
	if fs.calls != 1 {
		t.Fatalf("semantic searcher called in name-only mode")
	}
	if byName.Total != 1 || byName.Items[0].ID != a.ID {
		t.Fatalf("unexpected name-only result: %+v", byName)
	}

	// Searcher error falls back to keyword search.
	fs.err = errors.New("boom")
	fallback, err := svc.Search(ctx, "test-user", SearchParams{Query: "beta"})
	if err != nil {
		t.Fatalf("Search fallback: %v", err)
	}
	if fallback.Total != 1 || fallback.Items[0].ID != b.ID {
		t.Fatalf("expected keyword fallback to find beta, got %+v", fallback)
	}

	// Hits below the absolute semantic floor fall back to keyword matching.
	fs.err = nil
	fs.scores = map[string]float32{a.ID: 0.219, b.ID: 0.21, c.ID: 0.1}
	floor, err := svc.Search(ctx, "test-user", SearchParams{Query: "alpha"})
	if err != nil {
		t.Fatalf("Search floor: %v", err)
	}
	if fs.calls != 3 {
		t.Fatalf("expected semantic attempt before floor fallback, calls=%d", fs.calls)
	}
	if floor.Total != 1 || floor.Items[0].ID != a.ID {
		t.Fatalf("expected keyword fallback to find alpha, got %+v", floor)
	}
}

// insertTestEmbedding stores one normalized-ish test vector for mediaID.
func insertTestEmbedding(t *testing.T, tdb *db.TenantDB, userID, mediaID string, vec []float32) {
	t.Helper()
	if _, err := tdb.Exec(context.Background(),
		`INSERT INTO media_embeddings (media_id, user_id, model, dimensions, embedding, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 1)
		 ON CONFLICT (media_id) DO UPDATE
		 SET user_id = EXCLUDED.user_id, model = EXCLUDED.model,
		     dimensions = EXCLUDED.dimensions, embedding = EXCLUDED.embedding`,
		mediaID, userID, ai.EmbeddingModel, len(vec), ai.EncodeEmbedding(vec)); err != nil {
		t.Fatalf("insert embedding for %s: %v", mediaID, err)
	}
}

type fakeSimilarFinder struct {
	fakeSemantic
	similarCalls int
	sourceID     string
	similarCands map[string]bool
	hits         []ai.ScoredID
	similarErr   error
}

func (f *fakeSimilarFinder) RankSimilar(ctx context.Context, tdb *db.TenantDB, userID, mediaID string, candidateIDs []string) ([]ai.ScoredID, error) {
	f.similarCalls++
	f.sourceID = mediaID
	f.similarCands = make(map[string]bool, len(candidateIDs))
	for _, id := range candidateIDs {
		f.similarCands[id] = true
	}
	if f.similarErr != nil {
		return nil, f.similarErr
	}
	return f.hits, nil
}

func TestService_FindSimilar_RanksFiltersAndGates(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()

	mk := func(title, hash string) *MediaItem {
		it, _, err := svc.Create(ctx, "test-user", "", hash+".jpg", title, "image/jpeg", hash, 100, nil, nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		return it
	}
	source := mk("source", "sim-src")
	a := mk("a", "sim-a")
	b := mk("b", "sim-b")
	c := mk("c", "sim-c")
	vaulted := mk("vaulted", "sim-vault")
	trashed := mk("trashed", "sim-trash")
	if err := svc.Update(ctx, "test-user", vaulted.ID, map[string]interface{}{"is_vault": true}); err != nil {
		t.Fatalf("vault: %v", err)
	}
	if err := svc.Update(ctx, "test-user", trashed.ID, map[string]interface{}{"is_trash": true}); err != nil {
		t.Fatalf("trash: %v", err)
	}

	tdb, err := pool.Get(ctx, "test-user")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	for _, it := range []*MediaItem{source, a, b, c, vaulted, trashed} {
		insertTestEmbedding(t, tdb, "test-user", it.ID, []float32{1, 0})
	}

	finder := &fakeSimilarFinder{hits: []ai.ScoredID{
		{ID: a.ID, Score: 0.90},
		{ID: b.ID, Score: 0.80},
		{ID: c.ID, Score: 0.60}, // below both the floor and the relative margin
	}}
	svc.SetSemanticSearcher(finder)

	resp, err := svc.FindSimilar(ctx, "test-user", source.ID, false, 0)
	if err != nil {
		t.Fatalf("FindSimilar: %v", err)
	}
	if finder.similarCalls != 1 || finder.sourceID != source.ID {
		t.Fatalf("finder calls=%d source=%q", finder.similarCalls, finder.sourceID)
	}
	if finder.similarCands[a.ID] != true || finder.similarCands[source.ID] != true {
		t.Fatalf("expected non-trash candidates to include source and a: %+v", finder.similarCands)
	}
	if finder.similarCands[trashed.ID] || finder.similarCands[vaulted.ID] {
		t.Fatalf("locked run leaked trash/vault candidates: %+v", finder.similarCands)
	}
	if resp.Total != 2 || len(resp.Items) != 2 {
		t.Fatalf("expected 2 similar items, got total=%d len=%d", resp.Total, len(resp.Items))
	}
	if resp.Items[0].ID != a.ID || resp.Items[1].ID != b.ID {
		t.Fatalf("unexpected order: %s, %s", resp.Items[0].ID, resp.Items[1].ID)
	}
	if resp.Items[0].Similarity < 0.899 || resp.Items[0].Similarity > 0.901 {
		t.Fatalf("unexpected similarity: %v", resp.Items[0].Similarity)
	}

	// Limit caps the result set.
	limited, err := svc.FindSimilar(ctx, "test-user", source.ID, false, 1)
	if err != nil {
		t.Fatalf("FindSimilar limited: %v", err)
	}
	if limited.Total != 1 || len(limited.Items) != 1 || limited.Items[0].ID != a.ID {
		t.Fatalf("unexpected limited response: %+v", limited)
	}

	// Unlocked run includes vault candidates, still excludes trash.
	if _, err := svc.FindSimilar(ctx, "test-user", source.ID, true, 0); err != nil {
		t.Fatalf("FindSimilar unlocked: %v", err)
	}
	if !finder.similarCands[vaulted.ID] {
		t.Fatalf("unlocked run should include vault candidates")
	}
	if finder.similarCands[trashed.ID] {
		t.Fatalf("trash candidate leaked into similar query")
	}

	// Finder errors surface to the handler (which maps them to 500).
	finder.similarErr = errors.New("boom")
	if _, err := svc.FindSimilar(ctx, "test-user", source.ID, false, 0); err == nil {
		t.Fatal("expected finder error to propagate")
	}

	// No semantic searcher wired: graceful empty response.
	plain := NewService(pool, nil)
	empty, err := plain.FindSimilar(ctx, "test-user", source.ID, false, 0)
	if err != nil {
		t.Fatalf("FindSimilar without finder: %v", err)
	}
	if empty.Total != 0 || empty.Items == nil || len(empty.Items) != 0 {
		t.Fatalf("expected non-nil empty response, got %+v", empty)
	}
}

type fakeAIQueue struct {
	calls int
	user  string
	media string
	err   error
}

func (f *fakeAIQueue) EnqueueMedia(ctx context.Context, userID, mediaID string) error {
	f.calls++
	f.user = userID
	f.media = mediaID
	return f.err
}

func TestService_EnqueueAIForwardsAndIgnoresErrors(t *testing.T) {
	svc := NewService(nil, nil)
	svc.EnqueueAI(context.Background(), "u1", "m1") // no queue wired: no-op
	q := &fakeAIQueue{}
	svc.SetAIQueue(q)
	svc.EnqueueAI(context.Background(), "u1", "m1")
	if q.calls != 1 || q.user != "u1" || q.media != "m1" {
		t.Fatalf("unexpected enqueue: %+v", q)
	}
	q.err = errors.New("queue down")
	svc.EnqueueAI(context.Background(), "u1", "m2") // must not panic or fail caller
	if q.calls != 2 || q.media != "m2" {
		t.Fatalf("unexpected second enqueue: %+v", q)
	}
}

func TestService_ListWithSort_KeysetPagination(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()
	// Shared created_at to exercise the id tie-breaker, mixed sizes for
	// largest/smallest and titles for title sort.
	base := int64(1700000000000)
	ids := []string{"id-1", "id-2", "id-3", "id-4", "id-5"}
	for i, id := range ids {
		item, dup, err := svc.Create(ctx, "test-user", "", fmt.Sprintf("%s.jpg", id), fmt.Sprintf("Title %s", id),
			"image/jpeg", "kh"+id, int64((i+1)*100), nil, nil, nil, nil, nil, nil)
		if err != nil || dup {
			t.Fatalf("create %s: dup=%v err=%v", id, dup, err)
		}
		tdb, err := pool.Get(ctx, "test-user")
		if err != nil {
			t.Fatalf("tenant: %v", err)
		}
		if _, err := tdb.Exec(ctx,
			`UPDATE media SET created_at = $1, size = $2, title = $3 WHERE user_id = 'test-user' AND id = $4`,
			base, int64((i+1)*100), fmt.Sprintf("Title %d", (i*7)%5), item.ID); err != nil {
			t.Fatalf("update: %v", err)
		}
		tdb.Close()
	}

	sorts := []string{SortNewest, SortOldest, SortTitle, SortLargest, SortSmallest, SortTimeline}
	for _, sort := range sorts {
		t.Run(sort, func(t *testing.T) {
			seen := map[string]bool{}
			var order []string
			cursor := ""
			for page := 0; page < 10; page++ {
				resp, err := svc.ListWithSort(ctx, "test-user", nil, false, false, false, false, "", 1, 2, sort, cursor)
				if err != nil {
					t.Fatalf("page %d: %v", page, err)
				}
				if resp.Total != len(ids) {
					t.Fatalf("total = %d, want %d", resp.Total, len(ids))
				}
				for _, it := range resp.Items {
					if seen[it.ID] {
						t.Fatalf("duplicate id %s on page %d", it.ID, page)
					}
					seen[it.ID] = true
					order = append(order, it.ID)
				}
				if resp.NextCursor == "" {
					break
				}
				cursor = resp.NextCursor
			}
			if len(seen) != len(ids) {
				t.Fatalf("sort %s returned %d ids (%v), want %d", sort, len(seen), order, len(ids))
			}

			// Compare keyset order with the offset-based single-page order.
			full, err := svc.ListWithSort(ctx, "test-user", nil, false, false, false, false, "", 1, 100, sort, "")
			if err != nil {
				t.Fatalf("full list: %v", err)
			}
			for i, it := range full.Items {
				if order[i] != it.ID {
					t.Fatalf("sort %s order[%d] = %s, want %s (got %v)", sort, i, order[i], it.ID, order)
				}
			}
		})
	}
}

func TestService_GetDashboard_KeysetPagination(t *testing.T) {
	pool := setupTenantDB(t)
	svc := NewService(pool, nil)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		svc.Create(ctx, "test-user", "", fmt.Sprintf("d%d.jpg", i), fmt.Sprintf("Dash %d", i),
			"image/jpeg", fmt.Sprintf("dh%d", i), int64(100+i), nil, nil, nil, nil, nil, nil)
	}

	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < 10; page++ {
		resp, err := svc.GetDashboard(ctx, "test-user", DashboardParams{Limit: 2, Page: 1, Sort: SortNewest, Cursor: cursor})
		if err != nil {
			t.Fatalf("dashboard page %d: %v", page, err)
		}
		for _, it := range resp.Items {
			if seen[it.ID] {
				t.Fatalf("duplicate id %s", it.ID)
			}
			seen[it.ID] = true
		}
		if resp.NextCursor == "" {
			break
		}
		cursor = resp.NextCursor
	}
	if len(seen) != 5 {
		t.Fatalf("keyset dashboard returned %d items, want 5", len(seen))
	}
}
