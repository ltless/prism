package auth

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/ltless/prism/internal/dbtest"
	"golang.org/x/crypto/bcrypt"
)

func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()
	return dbtest.NewDB(t)
}

func hashPassword(t *testing.T, pw string) string {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	return string(h)
}

func TestService_Login_Valid(t *testing.T) {
	db := setupTestDB(t)
	pwh := hashPassword(t, "testpass")
	_, err := db.Exec("INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"user-1", "testuser", pwh, "admin")
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}

	svc := NewService(db, NewJWTManager("test-secret"), "", false)

	resp, err := svc.Login(&LoginRequest{Username: "testuser", Password: "testpass"})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if resp.Token == "" {
		t.Fatal("expected non-empty token")
	}
	if resp.UserID != "user-1" {
		t.Fatalf("expected user-1, got %s", resp.UserID)
	}
	if resp.Role != "admin" {
		t.Fatalf("expected admin, got %s", resp.Role)
	}
}

func TestService_Login_WrongPassword(t *testing.T) {
	db := setupTestDB(t)
	pwh := hashPassword(t, "testpass")
	_, err := db.Exec("INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"user-1", "testuser", pwh, "user")
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}

	svc := NewService(db, NewJWTManager("test-secret"), "", false)

	_, err = svc.Login(&LoginRequest{Username: "testuser", Password: "wrongpass"})
	if err == nil {
		t.Fatal("expected error for wrong password")
	}
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got: %v", err)
	}
}

func TestService_Login_UnknownUser(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(db, NewJWTManager("test-secret"), "", false)

	_, err := svc.Login(&LoginRequest{Username: "nobody", Password: "testpass"})
	if err == nil {
		t.Fatal("expected error for unknown user")
	}
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got: %v", err)
	}
}

func TestService_Register_Valid(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(db, NewJWTManager("test-secret"), "", false)

	resp, err := svc.Register(&RegisterRequest{Username: "newuser", Password: "testpass"})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if resp.Token == "" {
		t.Fatal("expected non-empty token")
	}
	if resp.Username != "newuser" {
		t.Fatalf("expected newuser, got %s", resp.Username)
	}
	if resp.Role != "user" {
		t.Fatalf("expected user, got %s", resp.Role)
	}
}

func TestService_Register_DuplicateUsername(t *testing.T) {
	db := setupTestDB(t)
	pwh := hashPassword(t, "testpass")
	_, err := db.Exec("INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"user-1", "existing", pwh, "user")
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}

	svc := NewService(db, NewJWTManager("test-secret"), "", false)

	_, err = svc.Register(&RegisterRequest{Username: "existing", Password: "testpass"})
	if err == nil {
		t.Fatal("expected error for duplicate username")
	}
	if !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("expected ErrUsernameTaken, got: %v", err)
	}
}

func TestService_Me_Valid(t *testing.T) {
	db := setupTestDB(t)
	pwh := hashPassword(t, "testpass")
	_, err := db.Exec("INSERT INTO users (id, username, password_hash, role) VALUES ($1, $2, $3, $4)",
		"user-1", "testuser", pwh, "admin")
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}

	svc := NewService(db, NewJWTManager("test-secret"), "", false)
	user, err := svc.Me("user-1")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if user.Username != "testuser" {
		t.Fatalf("expected testuser, got %s", user.Username)
	}
	if user.Role != "admin" {
		t.Fatalf("expected admin, got %s", user.Role)
	}
}

func TestService_Me_NotFound(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(db, NewJWTManager("test-secret"), "", false)

	_, err := svc.Me("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent user")
	}
}

func TestService_Register_EmptyUsername(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(db, NewJWTManager("test-secret"), "", false)

	_, err := svc.Register(&RegisterRequest{Username: "ab", Password: "testpass"})
	if err == nil {
		t.Fatal("expected error for short username")
	}
}

func TestService_Register_ShortPassword(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(db, NewJWTManager("test-secret"), "", false)

	_, err := svc.Register(&RegisterRequest{Username: "newuser", Password: "12345"})
	if err == nil {
		t.Fatal("expected error for short password")
	}
}

func TestService_ClaimsValidator_CachesPwdChangedAt(t *testing.T) {
	db := setupTestDB(t)
	pwh := hashPassword(t, "testpass")
	old := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if _, err := db.Exec(
		"INSERT INTO users (id, username, password_hash, role, password_changed_at) VALUES ($1, $2, $3, $4, $5)",
		"user-1", "testuser", pwh, "user", old); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	jwt := NewJWTManager("test-secret")
	svc := NewService(db, jwt, "", false)
	svc.SetClaimsValidator()

	token, err := jwt.Generate("user-1", "testuser", "user", old.Unix())
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	if _, err := jwt.Validate(token); err != nil {
		t.Fatalf("expected token valid before change: %v", err)
	}

	// Change password_changed_at behind the service's back. Within the TTL the
	// cached value is served so the token is still accepted (saving the DB
	// round trip on every request).
	future := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	if _, err := db.Exec("UPDATE users SET password_changed_at = $1 WHERE id = $2", future, "user-1"); err != nil {
		t.Fatalf("update pwd changed: %v", err)
	}
	if _, err := jwt.Validate(token); err != nil {
		t.Fatalf("expected cache hit to keep token valid within TTL: %v", err)
	}

	// Once the cache entry expires the next lookup sees the DB value and
	// rejects the old token.
	svc.pwdMu.Lock()
	entry := svc.pwdCache["user-1"]
	entry.expiresAt = time.Now().Add(-time.Second)
	svc.pwdCache["user-1"] = entry
	svc.pwdMu.Unlock()
	if _, err := jwt.Validate(token); err == nil {
		t.Fatal("expected old token rejected after cache expiry and password change")
	}
}

func TestService_ChangePassword_RevokesImmediately(t *testing.T) {
	db := setupTestDB(t)
	pwh := hashPassword(t, "testpass")
	old := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if _, err := db.Exec(
		"INSERT INTO users (id, username, password_hash, role, password_changed_at) VALUES ($1, $2, $3, $4, $5)",
		"user-1", "testuser", pwh, "user", old); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	jwt := NewJWTManager("test-secret")
	svc := NewService(db, jwt, "", false)
	svc.SetClaimsValidator()

	token, err := jwt.Generate("user-1", "testuser", "user", old.Unix())
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	if _, err := jwt.Validate(token); err != nil {
		t.Fatalf("expected token valid before change: %v", err)
	}

	if err := svc.ChangePassword("user-1", "testpass", "newpass123"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if _, err := jwt.Validate(token); err == nil {
		t.Fatal("expected old token rejected immediately after ChangePassword")
	}
}
