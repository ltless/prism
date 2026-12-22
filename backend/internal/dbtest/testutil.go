package dbtest

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// testDBURL is the connection string for the PostgreSQL test database.
// Resolution order: PRISM_TEST_DB (full URL) > PRISM_TEST_DB_PASSWORD >
// DATABASE_URL from the environment or backend/.env (retargeted at
// prism_test). No committed default password.
var testDBURL = buildTestDBURL()

func buildTestDBURL() string {
	if v := os.Getenv("PRISM_TEST_DB"); v != "" {
		return v
	}
	if v := os.Getenv("PRISM_TEST_DB_PASSWORD"); v != "" {
		return fmt.Sprintf("postgresql://prism:%s@localhost:5432/prism_test", v)
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		// best-effort read of backend/.env — keeps plain `go test` working
		// for local dev without exporting anything. Path is resolved from
		// this source file (not test cwd, which varies per package).
		if envPath, err := backendEnvPath(); err == nil {
			if data, err := os.ReadFile(envPath); err == nil {
				for _, line := range strings.Split(string(data), "\n") {
					if v, ok := strings.CutPrefix(line, "DATABASE_URL="); ok {
						url = strings.TrimSpace(v)
						break
					}
				}
			}
		}
	}
	if url != "" {
		// retarget at the test database
		if idx := strings.LastIndex(url, "/"); idx >= 0 {
			return url[:idx+1] + "prism_test"
		}
	}
	return "postgresql://prism:@localhost:5432/prism_test"
}

// backendEnvPath locates backend/.env relative to this file, independent of
// the test binary's working directory.
func backendEnvPath() (string, error) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("locate testutil.go")
	}
	return filepath.Join(filepath.Dir(thisFile), "..", "..", ".env"), nil
}

// NewDB creates an isolated schema inside the test database, runs migrations
// there, and returns a *sql.DB whose connections all use that schema as their
// search_path. Each test gets its own schema, so tests/packages can run in
// parallel against the shared prism_test database without truncating each
// other's rows. The schema is dropped via t.Cleanup.
func NewDB(t *testing.T) *sql.DB {
	t.Helper()

	admin, err := sql.Open("pgx", testDBURL)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := admin.Ping(); err != nil {
		admin.Close()
		t.Fatalf("ping test db: %v", err)
	}

	// Database-level bootstrap (extension + app role) is global, so serialize
	// it across parallel packages with an advisory lock.
	if err := withSetupLock(admin, func(tx *sql.Tx) error {
		if _, err := tx.Exec("CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public"); err != nil {
			return fmt.Errorf("ensure pg_trgm: %w", err)
		}
		var superuser, bypassRLS bool
		if err := tx.QueryRow("SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user").Scan(&superuser, &bypassRLS); err != nil {
			return fmt.Errorf("check test db role: %w", err)
		}
		if superuser || bypassRLS {
			if err := ensureAppRole(tx); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		admin.Close()
		t.Fatalf("test db bootstrap: %v", err)
	}

	schema, err := randomSchemaName()
	if err != nil {
		admin.Close()
		t.Fatalf("generate test schema name: %v", err)
	}

	// Determine whether the configured role bypasses RLS. CI uses a
	// non-superuser owner directly; local dev often connects as a superuser
	// and needs the separate prism_app role to exercise RLS faithfully.
	var superuser, bypassRLS bool
	if err := admin.QueryRow("SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user").Scan(&superuser, &bypassRLS); err != nil {
		admin.Close()
		t.Fatalf("check test db role: %v", err)
	}
	useAppRole := superuser || bypassRLS

	var testDB *sql.DB
	if useAppRole {
		if _, err := admin.Exec(fmt.Sprintf("CREATE SCHEMA %s AUTHORIZATION %s", quoteIdent(schema), quoteIdent(appRole))); err != nil {
			admin.Close()
			t.Fatalf("create test schema: %v", err)
		}
		appURL, err := withSearchPath(swapUser(testDBURL, appRole, appPassword), schema)
		if err != nil {
			admin.Close()
			t.Fatalf("build app test db url: %v", err)
		}
		testDB, err = sql.Open("pgx", appURL)
		if err != nil {
			admin.Close()
			t.Fatalf("open app test db: %v", err)
		}
		if err := testDB.Ping(); err != nil {
			testDB.Close()
			admin.Close()
			t.Fatalf("ping app test db: %v", err)
		}
	} else {
		if _, err := admin.Exec(fmt.Sprintf("CREATE SCHEMA %s", quoteIdent(schema))); err != nil {
			admin.Close()
			t.Fatalf("create test schema: %v", err)
		}
		// Scope the existing pooled connection to the isolated schema.
		// Re-open via URL so every connection in the pool gets search_path.
		scopedURL, err := withSearchPath(testDBURL, schema)
		if err != nil {
			admin.Close()
			t.Fatalf("build scoped test db url: %v", err)
		}
		testDB, err = sql.Open("pgx", scopedURL)
		if err != nil {
			admin.Close()
			t.Fatalf("open scoped test db: %v", err)
		}
		if err := testDB.Ping(); err != nil {
			testDB.Close()
			admin.Close()
			t.Fatalf("ping scoped test db: %v", err)
		}
	}

	if err := runMigrations(testDB); err != nil {
		testDB.Close()
		dropTestSchema(admin, schema)
		admin.Close()
		t.Fatalf("run migrations: %v", err)
	}

	t.Cleanup(func() {
		testDB.Close()
		dropTestSchema(admin, schema)
		admin.Close()
	})

	return testDB
}

// appRole is the non-superuser login used when the configured test DB role
// bypasses RLS (local dev often connects as a superuser/owner).
const appRole = "prism_app"

const appPassword = "prism_app_test"

// ensureAppRole creates/updates the fixed non-superuser test role. The caller
// holds a transaction-scoped advisory lock so parallel packages cannot race
// CREATE/ALTER ROLE.
func ensureAppRole(tx *sql.Tx) error {
	if _, err := tx.Exec(`DO $$ BEGIN
		IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '` + appRole + `') THEN
			CREATE ROLE ` + appRole + ` LOGIN;
		END IF;
	END $$`); err != nil {
		return fmt.Errorf("create %s: %w", appRole, err)
	}
	if _, err := tx.Exec(`ALTER ROLE ` + appRole + ` WITH LOGIN PASSWORD '` + appPassword + `' NOSUPERUSER NOBYPASSRLS`); err != nil {
		return fmt.Errorf("alter %s: %w", appRole, err)
	}
	return nil
}

// withSetupLock runs fn while holding a transaction-scoped advisory lock on
// the test database, serializing global DDL across test processes.
func withSetupLock(db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('prism_dbtest_setup'))"); err != nil {
		tx.Rollback()
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func randomSchemaName() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "prism_test_" + hex.EncodeToString(b[:]), nil
}

func quoteIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func dropTestSchema(admin *sql.DB, schema string) {
	if _, err := admin.Exec("DROP SCHEMA IF EXISTS " + quoteIdent(schema) + " CASCADE"); err != nil {
		// Cleanup failures must not mask the test result; surface as a log line.
		fmt.Fprintf(os.Stderr, "dbtest: drop schema %s: %v\n", schema, err)
	}
}

// withSearchPath adds a pgx runtime parameter setting search_path to the
// isolated schema while keeping public available for extensions (pg_trgm).
func withSearchPath(rawURL, schema string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// swapUser rewrites the userinfo of a postgres URL. Query params are kept.
func swapUser(rawURL, user, password string) string {
	at := strings.LastIndex(rawURL, "@")
	if at < 0 {
		return rawURL
	}
	scheme := strings.Index(rawURL, "://")
	if scheme < 0 {
		return rawURL
	}
	return rawURL[:scheme+3] + user + ":" + password + rawURL[at:]
}

// runMigrations executes the schema SQL to ensure all tables exist.
func runMigrations(db *sql.DB) error {
	if _, err := db.Exec(schemaSQL); err != nil {
		return fmt.Errorf("exec migration: %w", err)
	}
	return nil
}
