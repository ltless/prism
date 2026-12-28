package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/ltless/prism/internal/audit"
	"github.com/ltless/prism/internal/db"
	"github.com/ltless/prism/internal/dbtest"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/ltless/prism/internal/vault"
	"golang.org/x/crypto/bcrypt"
)

func setupAuthHandler(t *testing.T) (*echo.Echo, *Handler) {
	t.Helper()
	db := setupTestDB(t)
	h, _ := bcrypt.GenerateFromPassword([]byte("testpass"), bcrypt.MinCost)
	_, err := db.Exec("INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"user-1", "testuser", string(h), "admin")
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}

	jwt := NewJWTManager("test-secret")
	svc := NewService(db, jwt, "", false)
	handler := NewHandler(svc, vault.NewManager("test-secret"), audit.NewRecorder(nil))

	e := echo.New()
	return e, handler
}

func mustJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestHandler_Login_Valid(t *testing.T) {
	e, h := setupAuthHandler(t)
	body := mustJSON(LoginRequest{Username: "testuser", Password: "testpass"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := h.Login(c)
	if err != nil {
		t.Fatalf("Login returned error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// The raw JWT must not appear in the JSON body — the browser only gets
	// the HttpOnly auth_token cookie.
	if strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("response body must not contain a token: %s", rec.Body.String())
	}
	var resp AuthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Username != "testuser" {
		t.Fatalf("expected 'testuser', got '%s'", resp.Username)
	}

	setCookie := rec.Header().Get("Set-Cookie")
	if !strings.Contains(setCookie, "auth_token=") || !strings.Contains(setCookie, "HttpOnly") {
		t.Fatalf("expected HttpOnly auth_token cookie, got: %q", setCookie)
	}
}

func TestHandler_Login_WrongPassword(t *testing.T) {
	e, h := setupAuthHandler(t)
	body := mustJSON(LoginRequest{Username: "testuser", Password: "wrongpass"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := h.Login(c)
	he, ok := err.(*echo.HTTPError)
	if !ok {
		t.Fatalf("expected echo.HTTPError, got %T: %v", err, err)
	}
	if he.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", he.Code)
	}
	// Must NOT leak whether user exists vs wrong password
	msg := he.Message.(string)
	if !strings.Contains(msg, "invalid credentials") {
		t.Fatalf("expected generic 'invalid credentials', got '%s'", msg)
	}
}

// F11: legacy users with sub-6-char passwords must still be able to log in.
// Login validation requires the field but not a minimum length — the length
// rule is registration-time only.
func TestHandler_Login_ShortPasswordAllowed(t *testing.T) {
	db := setupTestDB(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("abc"), bcrypt.MinCost)
	_, err := db.Exec("INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"user-short", "shortpw", string(hash), "user")
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}

	jwt := NewJWTManager("test-secret")
	svc := NewService(db, jwt, "", false)
	handler := NewHandler(svc, vault.NewManager("test-secret"), audit.NewRecorder(nil))
	e := echo.New()

	body := mustJSON(LoginRequest{Username: "shortpw", Password: "abc"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	if err := handler.Login(c); err != nil {
		t.Fatalf("Login with short password returned error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestHandler_Login_EmptyBody(t *testing.T) {
	e, h := setupAuthHandler(t)
	// nil body → empty LoginRequest → validation fails → 400
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := h.Login(c)
	he, ok := err.(*echo.HTTPError)
	if !ok {
		t.Fatalf("expected echo.HTTPError, got %T: %v", err, err)
	}
	if he.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty body, got %d", he.Code)
	}
}

func TestHandler_Login_InvalidJSON(t *testing.T) {
	e, h := setupAuthHandler(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader([]byte(`not json`)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := h.Login(c)
	he, ok := err.(*echo.HTTPError)
	if !ok {
		t.Fatalf("expected echo.HTTPError, got %T: %v", err, err)
	}
	if he.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid JSON, got %d", he.Code)
	}
}

func TestHandler_Register_Valid(t *testing.T) {
	e, h := setupAuthHandler(t)
	body := mustJSON(RegisterRequest{Username: "newuser", Password: "newpass123"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := h.Register(c)
	if err != nil {
		t.Fatalf("Register returned error: %v", err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rec.Code)
	}

	var resp AuthResponse
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Username != "newuser" {
		t.Fatalf("expected 'newuser', got '%s'", resp.Username)
	}
	if strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("response body must not contain a token: %s", rec.Body.String())
	}
	setCookie := rec.Header().Get("Set-Cookie")
	if !strings.Contains(setCookie, "auth_token=") || !strings.Contains(setCookie, "HttpOnly") {
		t.Fatalf("expected HttpOnly auth_token cookie, got: %q", setCookie)
	}
}

func TestHandler_Register_Duplicate(t *testing.T) {
	e, h := setupAuthHandler(t)
	body := mustJSON(RegisterRequest{Username: "testuser", Password: "testpass"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := h.Register(c)
	he, ok := err.(*echo.HTTPError)
	if !ok {
		t.Fatalf("expected echo.HTTPError, got %T: %v", err, err)
	}
	if he.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate, got %d", he.Code)
	}
}

func TestHandler_Logout_RecordsAudit(t *testing.T) {
	sqlDB := dbtest.NewDB(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("testpass"), bcrypt.MinCost)
	if _, err := sqlDB.Exec("INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"user-1", "testuser", string(hash), "user"); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	jwt := NewJWTManager("test-secret")
	token, err := jwt.Generate("user-1", "testuser", "user")
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	svc := NewService(sqlDB, jwt, "", false)
	handler := NewHandler(svc, vault.NewManager("test-secret"), audit.NewRecorder(db.NewTenantPool(sqlDB)))

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	if err := handler.Logout(c); err != nil {
		t.Fatalf("Logout returned error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	pool := db.NewTenantPool(sqlDB)
	tdb, err := pool.Get(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("get tenant db: %v", err)
	}
	defer tdb.Close()
	var msg string
	if err := tdb.QueryRow(context.Background(),
		"SELECT message FROM error_logs WHERE user_id = $1 AND source = 'audit' ORDER BY id DESC LIMIT 1", "user-1",
	).Scan(&msg); err != nil {
		t.Fatalf("expected logout audit event, got: %v", err)
	}
	if msg != "audit:logout" {
		t.Fatalf("expected audit:logout, got %q", msg)
	}
}

// An invalid/expired token must still clear cookies and return 200.
func TestHandler_Logout_InvalidTokenStillClearsCookie(t *testing.T) {
	e, h := setupAuthHandler(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer not-a-valid-jwt")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	if err := h.Logout(c); err != nil {
		t.Fatalf("Logout returned error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), "auth_token=") {
		t.Fatalf("expected auth cookie cleared, got %q", rec.Header().Get("Set-Cookie"))
	}
}

func TestHandler_Login_NoBody(t *testing.T) {
	e, h := setupAuthHandler(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader([]byte(`{}`)))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := h.Login(c)
	he, ok := err.(*echo.HTTPError)
	if !ok {
		t.Fatalf("expected echo.HTTPError, got %T", err)
	}
	if he.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty body, got %d", he.Code)
	}
}

func TestHandler_RegistrationConfig(t *testing.T) {
	db := setupTestDB(t)
	jwt := NewJWTManager("test-secret")
	for _, requireInvite := range []bool{true, false} {
		svc := NewService(db, jwt, "", requireInvite)
		handler := NewHandler(svc, vault.NewManager("test-secret"), audit.NewRecorder(nil))
		e := echo.New()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/registration-config", nil)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)

		if err := handler.RegistrationConfig(c); err != nil {
			t.Fatalf("RegistrationConfig returned error: %v", err)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		var resp map[string]bool
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if resp["require_invite"] != requireInvite {
			t.Fatalf("require_invite = %v, want %v", resp["require_invite"], requireInvite)
		}
	}
}

func TestHandler_Register_WeakPassword(t *testing.T) {
	e, h := setupAuthHandler(t)
	body := mustJSON(RegisterRequest{Username: "newuser", Password: "abc"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	err := h.Register(c)
	he, ok := err.(*echo.HTTPError)
	if !ok {
		t.Fatalf("expected echo.HTTPError, got %T: %v", err, err)
	}
	if he.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for weak password, got %d", he.Code)
	}
}
