package migrations_test

import (
	"testing"

	"github.com/ltless/prism/internal/db/migrations"
	"github.com/ltless/prism/internal/dbtest"
)

func TestApplyRecordsAllMigrationsAndIsIdempotent(t *testing.T) {
	sqlDB := dbtest.NewDB(t)
	names, err := migrations.List()
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	if len(names) == 0 {
		t.Fatal("no migration files embedded")
	}

	count := func() int {
		t.Helper()
		var n int
		if err := sqlDB.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE name LIKE '____\\_%' ESCAPE '\\'").Scan(&n); err != nil {
			t.Fatalf("count ledger: %v", err)
		}
		return n
	}
	if got := count(); got != len(names) {
		t.Fatalf("ledger has %d numbered migrations, want %d", got, len(names))
	}

	// Re-running on an already-migrated DB must be a no-op.
	if err := migrations.Apply(sqlDB); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if got := count(); got != len(names) {
		t.Fatalf("after re-apply ledger has %d, want %d", got, len(names))
	}
}

func TestApplySkipsLegacyBaselineDataFix(t *testing.T) {
	sqlDB := dbtest.NewDB(t)
	if _, err := sqlDB.Exec(
		`INSERT INTO users (id, username, password_hash, role, storage_limit) VALUES ('legacy-user','legacy','hash','admin',0)`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	// Simulate an old deployment: only the pre-numbered ledger row exists.
	if _, err := sqlDB.Exec(`DELETE FROM schema_migrations WHERE name LIKE '____\_%' ESCAPE '\'`); err != nil {
		t.Fatalf("clear ledger: %v", err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO schema_migrations (name) VALUES ('f6_storage_limit_zero_to_null') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatalf("insert baseline: %v", err)
	}

	if err := migrations.Apply(sqlDB); err != nil {
		t.Fatalf("apply legacy: %v", err)
	}
	var limit *int64
	if err := sqlDB.QueryRow(`SELECT storage_limit FROM users WHERE id = 'legacy-user'`).Scan(&limit); err != nil {
		t.Fatalf("read storage_limit: %v", err)
	}
	if limit == nil || *limit != 0 {
		t.Fatalf("legacy storage_limit = %v, want 0 (F6 fix must not replay)", limit)
	}

	names, _ := migrations.List()
	var n int
	if err := sqlDB.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE name LIKE '____\_%' ESCAPE '\'`).Scan(&n); err != nil {
		t.Fatalf("count ledger: %v", err)
	}
	if n != len(names) {
		t.Fatalf("legacy DB marked %d migrations, want %d", n, len(names))
	}
}
