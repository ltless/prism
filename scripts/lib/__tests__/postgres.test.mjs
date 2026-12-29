import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

const require = createRequire(import.meta.url);
const { Postgres } = require('../postgres');

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..', '..');
const MIGRATIONS_DIR = path.join(ROOT, 'backend', 'internal', 'db', 'migrations');

function quoteIdent(name) {
  return `"${String(name).replace(/"/g, '""')}"`;
}

function resolveTestDbUrl() {
  if (process.env.PRISM_TEST_DB) return process.env.PRISM_TEST_DB;
  if (process.env.PRISM_TEST_DB_PASSWORD) {
    return `postgresql://prism:${process.env.PRISM_TEST_DB_PASSWORD}@localhost:5432/prism_test`;
  }
  let url = process.env.DATABASE_URL;
  if (!url) {
    const envPath = path.join(ROOT, 'backend', '.env');
    if (fs.existsSync(envPath)) {
      const content = fs.readFileSync(envPath, 'utf8').replace(/\r\n?/g, '\n');
      const match = content.match(/^DATABASE_URL=(.*)$/m);
      if (match) url = match[1].trim();
    }
  }
  if (!url) return '';
  try {
    const parsed = new URL(url);
    parsed.pathname = '/prism_test';
    return parsed.toString();
  } catch {
    return '';
  }
}

function withSearchPath(baseUrl, schema) {
  const parsed = new URL(baseUrl);
  parsed.searchParams.set('options', `-csearch_path=${schema},public`);
  return parsed.toString();
}

function migrationNames() {
  return fs.readdirSync(MIGRATIONS_DIR)
    .filter((name) => name.endsWith('.sql'))
    .sort();
}

function ledgerNames(pg) {
  const res = pg.pgQuery('SELECT name FROM schema_migrations ORDER BY name;');
  if (!res.ok) throw new Error(`read ledger: ${res.error}`);
  return res.value ? res.value.split(/\r?\n/).filter(Boolean) : [];
}

// withIsolatedSchema creates a throwaway schema inside the test database and
// returns a Postgres wrapper whose psql connections resolve unqualified objects
// there first (public stays on the path for extensions like pg_trgm).
function withIsolatedSchema(ctx, fn) {
  const baseUrl = resolveTestDbUrl();
  if (!baseUrl) {
    ctx.skip();
    return undefined;
  }
  const admin = new Postgres(baseUrl);
  admin.findBinaries();
  if (!admin.psqlPath) {
    ctx.skip();
    return undefined;
  }
  if (!admin.canConnect().ok) {
    ctx.skip();
    return undefined;
  }

  const schema = `prism_setup_test_${process.pid}_${crypto.randomBytes(4).toString('hex')}`;
  const created = admin.pgExec(`CREATE SCHEMA ${quoteIdent(schema)};`);
  if (!created.ok) throw new Error(`create test schema: ${created.error}`);

  const pg = new Postgres(withSearchPath(baseUrl, schema));
  pg.findBinaries();
  // applySchema uses inherited stdio for interactive setup progress; tests
  // capture it so the vitest report stays readable.
  const rawPsqlSync = pg.psqlSync.bind(pg);
  pg.psqlSync = (args, opts = {}) => {
    if (Array.isArray(opts.stdio)) {
      opts = { ...opts, stdio: ['pipe', 'pipe', 'pipe'] };
    }
    return rawPsqlSync(args, opts);
  };
  try {
    return fn({ admin, pg, schema });
  } finally {
    admin.pgExec(`DROP SCHEMA IF EXISTS ${quoteIdent(schema)} CASCADE;`);
  }
}

describe('applySchema', () => {
  beforeEach(() => {
    vi.spyOn(console, 'log').mockImplementation(() => {});
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('applies all numbered migrations to a fresh schema and is idempotent', (ctx) => {
    withIsolatedSchema(ctx, ({ pg }) => {
      const names = migrationNames();
      expect(names.length).toBeGreaterThan(0);

      pg.applySchema();
      expect(ledgerNames(pg)).toEqual(names);
      expect(pg.pgQuery("SELECT to_regclass('users');").value).toMatch(/users$/);

      // Re-running on an already-migrated schema must not re-apply anything.
      pg.applySchema();
      expect(ledgerNames(pg)).toEqual(names);
    });
  });

  it('rolls back a failed migration without recording a ledger row', (ctx) => {
    withIsolatedSchema(ctx, ({ pg }) => {
      const original = pg.psqlSync.bind(pg);
      let injected = false;
      pg.psqlSync = (args, opts = {}) => {
        // Inject a failing statement at the end of 0002's transaction so DDL
        // earlier in that file must roll back with the ledger insert.
        if (!injected && opts.input && opts.input.includes('Tenant-aware composite FKs')) {
          injected = true;
          const broken = opts.input.replace(
            /COMMIT;\s*$/,
            'SELECT 1/0;\nCOMMIT;\n',
          );
          return original(args, { ...opts, input: broken });
        }
        return original(args, opts);
      };

      expect(() => pg.applySchema()).toThrow(/schema push failed on 0002_composite_fks\.sql/);
      expect(injected).toBe(true);
      expect(ledgerNames(pg)).toEqual(['0001_schema.sql']);
      // The unique index created by 0002 must not survive the rollback.
      expect(pg.pgQuery("SELECT to_regclass('uq_folders_id_user');").value).toBe('');
    });
  });

  it('marks a legacy baseline as migrated without replaying data fixes', (ctx) => {
    withIsolatedSchema(ctx, ({ pg }) => {
      const names = migrationNames();
      pg.applySchema();

      // Simulate an old deployment: only the pre-numbered fix is in the ledger
      // and a user still has the legacy storage_limit = 0 sentinel.
      expect(pg.pgExec('DELETE FROM schema_migrations;').ok).toBe(true);
      expect(pg.pgExec(
        "INSERT INTO schema_migrations (name) VALUES ('f6_storage_limit_zero_to_null');",
      ).ok).toBe(true);
      expect(pg.pgExec(
        "INSERT INTO users (id, username, password_hash, role, storage_limit) VALUES ('legacy-user', 'legacy', 'hash', 'admin', 0);",
      ).ok).toBe(true);

      pg.applySchema();

      expect(pg.pgQuery("SELECT storage_limit FROM users WHERE id = 'legacy-user';").value).toBe('0');
      const ledger = ledgerNames(pg);
      for (const name of names) {
        expect(ledger).toContain(name);
      }
      expect(ledger).toContain('f6_storage_limit_zero_to_null');
    });
  });
});
