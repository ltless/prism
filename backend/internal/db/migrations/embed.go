// Package migrations owns the numbered PostgreSQL migration files and the
// runner that applies them exactly once, tracked in schema_migrations.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

//go:embed *.sql
var files embed.FS

// migrationLockKey is the advisory lock id serializing concurrent runners
// (multiple server instances booting against the same database).
const migrationLockKey = 0x707269736d // "prism"

// baselineFix names the pre-numbered one-shot data fix recorded by older
// postgres.sql deployments. Kept so existing ledgers stay meaningful.
const baselineFix = "f6_storage_limit_zero_to_null"

// List returns the numbered migration files in lexical order.
func List() ([]string, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

// Apply runs every pending numbered migration in a transaction while holding
// a session-level advisory lock. Each applied file is recorded by name in
// schema_migrations so restarts skip it.
//
// Legacy databases created by the old monolithic postgres.sql already have
// every table and the baseline ledger row; they are marked as having all
// current migrations applied without re-executing the DDL.
func Apply(db *sql.DB) error {
	if err := ensureLedger(db); err != nil {
		return err
	}

	conn, err := db.Conn(context.Background())
	if err != nil {
		return fmt.Errorf("acquire migration conn: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(context.Background(), "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	defer conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockKey)

	names, err := List()
	if err != nil {
		return err
	}

	applied, err := appliedNames(conn)
	if err != nil {
		return err
	}

	// Legacy baseline: an existing schema with the pre-numbered ledger row
	// but no numbered entries predates this runner; record the current set so
	// idempotent DDL (and the F6 data fix) is not re-run against it. New
	// migrations added later still run because they won't be in applied.
	hasNumbered := false
	for _, name := range names {
		if applied[name] {
			hasNumbered = true
			break
		}
	}
	if !hasNumbered {
		legacy, err := isLegacyBaseline(conn)
		if err != nil {
			return err
		}
		if legacy {
			for _, name := range names {
				if err := recordApplied(conn, name); err != nil {
					return err
				}
			}
			return nil
		}
	}

	for _, name := range names {
		if applied[name] {
			continue
		}
		sqlBytes, err := files.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		if err := applyOne(conn, name, string(sqlBytes)); err != nil {
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
	}
	return nil
}

func ensureLedger(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		name       TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`); err != nil {
		return fmt.Errorf("create migration ledger: %w", err)
	}
	return nil
}

func appliedNames(conn *sql.Conn) (map[string]bool, error) {
	rows, err := conn.QueryContext(context.Background(), "SELECT name FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("read migration ledger: %w", err)
	}
	defer rows.Close()
	applied := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan migration ledger: %w", err)
		}
		applied[name] = true
	}
	return applied, rows.Err()
}

func isLegacyBaseline(conn *sql.Conn) (bool, error) {
	var hasUsers bool
	if err := conn.QueryRowContext(context.Background(),
		"SELECT EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = current_schema() AND tablename = 'users')").Scan(&hasUsers); err != nil {
		return false, fmt.Errorf("check users table: %w", err)
	}
	if !hasUsers {
		return false, nil
	}
	var hasFix bool
	if err := conn.QueryRowContext(context.Background(),
		"SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)", baselineFix).Scan(&hasFix); err != nil {
		return false, fmt.Errorf("check baseline ledger row: %w", err)
	}
	return hasFix, nil
}

func recordApplied(conn *sql.Conn, name string) error {
	_, err := conn.ExecContext(context.Background(),
		"INSERT INTO schema_migrations (name) VALUES ($1) ON CONFLICT (name) DO NOTHING", name)
	if err != nil {
		return fmt.Errorf("record migration %s: %w", name, err)
	}
	return nil
}

// applyOne executes one migration file and records it in a single transaction,
// so a failed migration leaves neither partial DDL nor a ledger row behind.
func applyOne(conn *sql.Conn, name, sqlText string) error {
	ctx := context.Background()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, sqlText); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO schema_migrations (name) VALUES ($1)", name); err != nil {
		return err
	}
	return tx.Commit()
}
