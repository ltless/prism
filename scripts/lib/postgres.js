/* eslint-disable @typescript-eslint/no-require-imports */
const fs = require('fs');
const path = require('path');
const crypto = require('crypto');
const { spawnSync } = require('child_process');

const {
  ROOT,
  findOnPath,
  maskDbUrl,
  parseDatabaseUrl,
  quoteSqlIdent,
  sleepMs,
} = require('./util');
const { YL, RD, BOLD, GR, RS, ok, warn, err, SetupError } = require('./ui');
const { createPrompt, askSecret } = require('./prompt');
const { forceEnvValue } = require('./env');

function sortedVersionDirs(baseDir) {
  if (!fs.existsSync(baseDir)) return [];
  try {
    return fs.readdirSync(baseDir)
      .filter((name) => /^\d+(\.\d+)?$/.test(name))
      .sort((a, b) => {
        // Prefer PostgreSQL 16 (matches CI), then newest first.
        if (a === '16') return -1;
        if (b === '16') return 1;
        return parseFloat(b) - parseFloat(a);
      })
      .map((name) => path.join(baseDir, name, 'bin'));
  } catch {
    return [];
  }
}

function findPgBinary(name) {
  const onPath = findOnPath(name);
  if (onPath) {
    const probe = spawnSync(onPath, ['--version'], { stdio: 'pipe' });
    if (probe.status === 0) return onPath;
  }

  const exe = process.platform === 'win32' ? `${name}.exe` : name;
  const candidates = [];

  // pg_config --bindir catches Homebrew/Postgres.app/versioned installs that
  // are not on PATH (common when multiple PostgreSQL versions are installed).
  const pgConfig = findOnPath('pg_config');
  if (pgConfig) {
    const result = spawnSync(pgConfig, ['--bindir'], { stdio: 'pipe', encoding: 'utf8' });
    if (result.status === 0 && result.stdout.trim()) candidates.push(result.stdout.trim());
  }

  if (process.platform === 'win32') {
    candidates.push(...sortedVersionDirs('C:\\Program Files\\PostgreSQL'));
    candidates.push(...sortedVersionDirs('C:\\Program Files (x86)\\PostgreSQL'));
  } else if (process.platform === 'darwin') {
    candidates.push(
      '/Applications/Postgres.app/Contents/Versions/latest/bin',
      '/opt/homebrew/opt/postgresql@16/bin',
      '/usr/local/opt/postgresql@16/bin',
      '/opt/homebrew/bin',
      '/usr/local/bin',
    );
  } else {
    candidates.push('/usr/lib/postgresql/16/bin', ...sortedVersionDirs('/usr/lib/postgresql'));
  }

  for (const dir of candidates) {
    const fullPath = path.join(dir, exe);
    if (fs.existsSync(fullPath)) return fullPath;
  }
  return null;
}

function isLocalDatabase(url) {
  const parsed = parseDatabaseUrl(url);
  return ['localhost', '127.0.0.1', '::1', '[::1]'].includes(parsed.hostname);
}

function testDbUrlFor(url) {
  const idx = url.lastIndexOf('/');
  if (idx < 0) return null;
  const queryIdx = url.indexOf('?', idx);
  const suffix = queryIdx >= 0 ? url.slice(queryIdx) : '';
  return `${url.slice(0, idx + 1)}prism_test${suffix}`;
}

function dockerExe() {
  return findOnPath('docker') || 'docker';
}

function dockerAvailable() {
  const exe = findOnPath('docker');
  if (!exe) return false;
  const result = spawnSync(exe, ['--version'], { stdio: 'pipe' });
  return result.status === 0;
}

function dockerRunning() {
  // inspect succeeds for stopped containers too — check the actual state.
  try {
    const result = spawnSync(dockerExe(), ['inspect', '-f', '{{.State.Running}}', 'prism-postgres'], {
      stdio: 'pipe',
      encoding: 'utf8',
    });
    return result.status === 0 && result.stdout.trim() === 'true';
  } catch {
    return false;
  }
}

function sqlLiteral(value) {
  return `'${String(value).replace(/'/g, "''")}'`;
}

function psqlSuperuserCommand(psqlPath) {
  if (process.platform === 'win32') {
    const exe = psqlPath && psqlPath !== 'psql' ? psqlPath : 'psql';
    return `& "${exe}" -U postgres -d postgres`;
  }
  if (process.platform === 'darwin') return 'psql -U postgres -d postgres';
  return 'sudo -u postgres psql -d postgres';
}

function printNativeInstallHelp(dbUser, dbName, opts = {}) {
  console.log('');
  if (process.platform === 'win32') {
    console.log(`  ${BOLD}Install native PostgreSQL 16 on Windows:${RS}`);
    console.log('    winget install --id PostgreSQL.PostgreSQL.16');
    console.log('    (or download from https://www.postgresql.org/download/windows/)');
  } else if (process.platform === 'darwin') {
    console.log(`  ${BOLD}Install native PostgreSQL 16 on macOS:${RS}`);
    console.log('    brew install postgresql@16 && brew services start postgresql@16');
  } else {
    console.log(`  ${BOLD}Install native PostgreSQL 16 on Linux:${RS}`);
    console.log('    sudo apt update && sudo apt install -y postgresql-16');
  }
  console.log('');
  console.log(`  ${BOLD}Then create the prism role & databases:${RS}`);
  printSqlBootstrapHelp(dbUser, dbName, opts);
  console.log('');
  console.log(`  ${YL}Or, if you still want Docker:${RS} pnpm run setup -- --docker`);
}

function printSqlBootstrapHelp(dbUser, dbName, opts = {}) {
  const { dbPassword = '', psqlPath = null, authFailed = false } = opts;
  const safeUser = quoteSqlIdent(dbUser);
  const passwordLiteral = dbPassword
    ? sqlLiteral(dbPassword)
    : "'<password-from-backend-.env>'";
  const createDbGexec = (name) => {
    const createSql = `CREATE DATABASE ${quoteSqlIdent(name)} OWNER ${safeUser}`;
    return `SELECT ${sqlLiteral(createSql)} WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = ${sqlLiteral(name)}) \\gexec`;
  };

  console.log('');
  if (authFailed) {
    console.log(`  ${BOLD}PostgreSQL is running, but login as role "${dbUser}" failed.${RS}`);
    console.log(`  ${YL}The password in backend/.env (DATABASE_URL) does not match the PostgreSQL role.${RS}`);
    console.log(`  ${YL}This is the PostgreSQL password — NOT the admin password from step 2.${RS}`);
  } else {
    console.log(`  ${BOLD}Use the password from DATABASE_URL in backend/.env:${RS}`);
  }
  console.log('');
  console.log(`  ${BOLD}Run psql as the postgres superuser:${RS}`);
  console.log(`    ${psqlSuperuserCommand(psqlPath)}`);
  console.log(`  ${BOLD}then paste:${RS}`);
  console.log('    DO $$ BEGIN');
  console.log(`      IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = ${sqlLiteral(dbUser)}) THEN`);
  console.log(`        ALTER ROLE ${safeUser} WITH LOGIN PASSWORD ${passwordLiteral};`);
  console.log('      ELSE');
  console.log(`        CREATE ROLE ${safeUser} LOGIN PASSWORD ${passwordLiteral} NOSUPERUSER;`);
  console.log('      END IF;');
  console.log('    END $$;');
  console.log(`    ${createDbGexec(dbName)}`);
  console.log(`    ${createDbGexec('prism_test')}`);
  console.log('    \\q');
}

class Postgres {
  constructor(databaseUrl) {
    this.url = databaseUrl;
    const parsed = parseDatabaseUrl(databaseUrl);
    this.dbName = parsed.database || 'prism';
    this.dbUser = parsed.username || 'prism';
    this.dbPassword = parsed.password || '';
    this.usingDocker = false;
    this.psqlPath = null;
    this.pgIsReadyPath = null;
  }

  findBinaries() {
    this.psqlPath = findPgBinary('psql');
    this.pgIsReadyPath = findPgBinary('pg_isready');
  }

  psqlSync(args, opts = {}) {
    const baseOpts = { encoding: 'utf8', stdio: 'pipe', ...opts };
    if (this.usingDocker) {
      const flags = baseOpts.input ? ['-i'] : [];
      return spawnSync(dockerExe(), [
        'exec', ...flags, 'prism-postgres',
        'psql', '-U', this.dbUser, '-d', this.dbName,
        '-v', 'ON_ERROR_STOP=1', ...args,
      ], baseOpts);
    }
    if (!this.psqlPath) {
      return {
        status: 127,
        stdout: '',
        stderr: 'psql binary not found (install PostgreSQL 16 or add its bin directory to PATH)',
      };
    }
    return spawnSync(this.psqlPath, [this.url, '-v', 'ON_ERROR_STOP=1', ...args], baseOpts);
  }

  pgReachable() {
    if (this.usingDocker) return this.canConnect().ok;
    if (!this.pgIsReadyPath) return false;
    const result = spawnSync(this.pgIsReadyPath, ['-d', this.url], { stdio: 'pipe' });
    return result.status === 0;
  }

  canConnect(targetUrl = this.url) {
    const parsed = parseDatabaseUrl(targetUrl);
    if (this.usingDocker) {
      const result = spawnSync(dockerExe(), [
        'exec', 'prism-postgres',
        'psql', '-U', parsed.username || this.dbUser, '-d', parsed.database,
        '-v', 'ON_ERROR_STOP=1', '-t', '-A', '-c', 'SELECT 1',
      ], { stdio: 'pipe', encoding: 'utf8' });
      if (result.status === 0) return { ok: true };
      return { ok: false, reason: 'connect_error', detail: (result.stderr || result.stdout || '').trim() };
    }
    if (!this.psqlPath) return { ok: false, reason: 'missing_psql', detail: 'psql not found' };
    const result = spawnSync(this.psqlPath, [
      targetUrl, '-v', 'ON_ERROR_STOP=1', '-t', '-A', '-c', 'SELECT 1',
    ], { stdio: 'pipe', encoding: 'utf8' });
    if (result.status === 0) return { ok: true };
    return { ok: false, reason: 'connect_error', detail: (result.stderr || result.stdout || '').trim() };
  }

  pgQuery(sql, vars = []) {
    const varArgs = vars.flatMap(([k, v]) => ['-v', `${k}=${v}`]);
    const result = this.psqlSync([...varArgs, '-t', '-A'], { input: `${sql}\n` });
    if (result.status !== 0) {
      return { ok: false, value: '', error: (result.stderr || result.stdout || `psql exited with ${result.status}`).trim() };
    }
    return { ok: true, value: (result.stdout || '').trim(), error: '' };
  }

  pgExec(sql, vars = []) {
    const varArgs = vars.flatMap(([k, v]) => ['-v', `${k}=${v}`]);
    const result = this.psqlSync(varArgs, { input: `${sql}\n` });
    if (result.status !== 0) {
      return { ok: false, error: (result.stderr || result.stdout || `psql exited with ${result.status}`).trim() };
    }
    return { ok: true, error: '' };
  }

  applySchema() {
    const migrationsDir = path.join(ROOT, 'backend/internal/db/migrations');
    const migrationFiles = fs.readdirSync(migrationsDir)
      .filter((name) => name.endsWith('.sql'))
      .sort();
    if (migrationFiles.length === 0) {
      throw new SetupError(`no migration files found in ${migrationsDir}`);
    }

    const ledgerSql = 'CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW());';
    const ledgerResult = this.psqlSync([], { input: `${ledgerSql}\n`, stdio: ['pipe', 'inherit', 'inherit'] });
    if (ledgerResult.status !== 0) {
      throw new SetupError('failed to create migration ledger. verify the prism role owns the database and postgres is running.');
    }

    const appliedRes = this.pgQuery('SELECT name FROM schema_migrations;');
    if (!appliedRes.ok) {
      throw new SetupError(`failed to read migration ledger: ${appliedRes.error}`);
    }
    const applied = new Set(appliedRes.value ? appliedRes.value.split(/\r?\n/).filter(Boolean) : []);

    // Match the Go runner's legacy handling: a database that pre-dates the
    // numbered migrations has the old baseline ledger row and already has all
    // current DDL; record the numbered set so old one-shot fixes are not replayed.
    const hasNumbered = migrationFiles.some((name) => applied.has(name));
    if (!hasNumbered) {
      const tableCheck = this.pgQuery("SELECT to_regclass('public.users');");
      if (!tableCheck.ok) {
        throw new SetupError(`failed to inspect database schema: ${tableCheck.error}`);
      }
      if (tableCheck.value && applied.has('f6_storage_limit_zero_to_null')) {
        const recordSql = migrationFiles
          .map((file) => `INSERT INTO schema_migrations (name) VALUES ('${file.replace(/'/g, "''")}') ON CONFLICT (name) DO NOTHING;`)
          .join('\n');
        const recordRes = this.pgExec(recordSql);
        if (!recordRes.ok) {
          throw new SetupError(`failed to mark legacy migrations: ${recordRes.error}`);
        }
        ok(`schema already exists (marked ${migrationFiles.length} migrations as applied)`);
        return;
      }
    }

    let appliedCount = 0;
    for (const file of migrationFiles) {
      if (applied.has(file)) continue;
      const migrationSql = fs.readFileSync(path.join(migrationsDir, file), 'utf8');
      const escaped = file.replace(/'/g, "''");
      const input = `BEGIN;
${migrationSql}
INSERT INTO schema_migrations (name) VALUES ('${escaped}') ON CONFLICT (name) DO NOTHING;
COMMIT;
`;
      const schemaResult = this.psqlSync([], { input, stdio: ['pipe', 'inherit', 'inherit'] });
      if (schemaResult.status !== 0) {
        throw new SetupError(`schema push failed on ${file}. verify the prism role owns the database and postgres is running.`);
      }
      appliedCount++;
    }
    ok(appliedCount > 0 ? `schema applied (${appliedCount} migrations)` : 'schema already up to date');
  }

  ensureAdmin(username, password) {
    const existing = this.pgQuery("SELECT id FROM users WHERE username = :'username';", [['username', username]]);
    if (!existing.ok) {
      throw new SetupError(`failed to query users table: ${existing.error}`);
    }

    const bcryptjs = require('bcryptjs');
    const hash = bcryptjs.hashSync(password, 10);

    if (existing.value) {
      const promote = this.pgExec(
        "UPDATE users SET role = 'admin', password_hash = :'password_hash', password_changed_at = NOW(), updated_at = NOW() WHERE username = :'username';",
        [['password_hash', hash], ['username', username]],
      );
      if (!promote.ok) {
        throw new SetupError(`failed to update user "${username}": ${promote.error}`);
      }
      ok(`user "${username}" already exists — password updated and promoted to admin`);
      return;
    }

    const userId = crypto.randomUUID();
    const insertSql = "INSERT INTO users (id, username, password_hash, role, has_completed_setup, created_at, updated_at) VALUES (:'user_id', :'username', :'password_hash', 'admin', true, NOW(), NOW());";
    const insertRes = this.pgExec(insertSql, [
      ['user_id', userId],
      ['username', username],
      ['password_hash', hash],
    ]);
    if (insertRes.ok) {
      ok(`admin user "${username}" created`);
      return;
    }

    err(`failed to create admin user: ${insertRes.error}`);
    console.log('  manual fallback:');
    console.log(`  psql "${maskDbUrl(this.url)}" -c "INSERT INTO users (id, username, password_hash, role, has_completed_setup, created_at, updated_at) VALUES (gen_random_uuid(), '${username.replace(/'/g, "''")}', '<bcrypt-hash>', 'admin', true, NOW(), NOW())"`);
    throw new SetupError('admin creation failed', { silent: true });
  }

  // Create prism_test when the current DB role is allowed to (Docker's prism
  // user is a superuser; native roles often are not). Non-fatal either way.
  ensureTestDatabase() {
    if (!isLocalDatabase(this.url)) return;
    const testUrl = testDbUrlFor(this.url);
    if (!testUrl) return;

    if (this.canConnect(testUrl).ok) {
      ok('prism_test database ready');
      return;
    }

    const testDbName = parseDatabaseUrl(testUrl).database || 'prism_test';
    const exists = this.pgQuery("SELECT 1 FROM pg_database WHERE datname = :'dbname';", [['dbname', testDbName]]);
    if (exists.ok && !exists.value) {
      const create = this.pgExec(`CREATE DATABASE ${quoteSqlIdent(testDbName)} OWNER ${quoteSqlIdent(this.dbUser)};`);
      if (create.ok && this.canConnect(testUrl).ok) {
        ok(`created ${testDbName} database (for go test)`);
        return;
      }
    }

    warn(`${testDbName} database is not reachable yet (needed for \`cd backend && go test ./...\`).`);
    console.log(`    CREATE DATABASE ${quoteSqlIdent(testDbName)} OWNER ${quoteSqlIdent(this.dbUser)};`);
  }
}

function replaceUrlPassword(rawUrl, password) {
  try {
    const parsed = new URL(rawUrl);
    parsed.password = encodeURIComponent(password);
    return parsed.toString();
  } catch {
    return `postgresql://prism:${encodeURIComponent(password)}@localhost:5432/prism`;
  }
}

async function promptForDatabasePassword(pg, env, dbUrl) {
  const { rl, state } = createPrompt();
  try {
    for (let attempt = 0; attempt < 3; attempt++) {
      const password = await askSecret(
        rl,
        `PostgreSQL password for role "${pg.dbUser}" (leave blank to skip)`,
        state,
      );
      if (!password) return false;

      const candidateUrl = replaceUrlPassword(dbUrl, password);
      if (pg.canConnect(candidateUrl).ok) {
        pg.url = candidateUrl;
        pg.dbPassword = password;
        if (env) {
          env.dbUrl = candidateUrl;
          env.pgPassword = password;
        }
        forceEnvValue('backend/.env', 'DATABASE_URL', candidateUrl);
        forceEnvValue('.env.local', 'DATABASE_URL', candidateUrl);
        ok(`connected to native PostgreSQL as "${pg.dbUser}"`);
        ok('saved your password to backend/.env + .env.local (DATABASE_URL)');
        return true;
      }
      err('PostgreSQL rejected that password. try again.');
    }
    return false;
  } finally {
    rl.close();
  }
}

async function ensurePostgres({ useDocker = false, env = {} } = {}) {
  const dbUrl = env.dbUrl;
  if (!dbUrl) throw new SetupError('DATABASE_URL is not configured');

  const pg = new Postgres(dbUrl);

  if (dockerRunning()) {
    pg.usingDocker = true;
    ok('prism-postgres (docker) already running — reusing it');
    return pg;
  }

  if (useDocker) {
    if (!dockerAvailable()) {
      err('--docker was passed, but Docker is not installed or not on PATH.');
      printNativeInstallHelp(pg.dbUser, pg.dbName, { dbPassword: env.pgPassword });
      throw new SetupError('docker unavailable', { silent: true });
    }
    const composeEnv = {
      ...process.env,
      POSTGRES_PASSWORD: env.pgPassword,
      JWT_SECRET: env.jwtSecret,
      ENCRYPTION_MASTER_KEY: env.encKey,
      AUTH_SECRET: env.authSecret,
    };
    const result = spawnSync(dockerExe(), ['compose', 'up', '-d', 'postgres'], {
      cwd: ROOT,
      env: composeEnv,
      stdio: ['ignore', 'inherit', 'inherit'],
    });
    if (result.status !== 0) {
      err('docker compose failed to start postgres.');
      printNativeInstallHelp(pg.dbUser, pg.dbName, { dbPassword: env.pgPassword });
      throw new SetupError('docker compose failed', { silent: true });
    }
    process.stdout.write('  waiting for postgres to be ready');
    let ready = false;
    for (let i = 0; i < 30; i++) {
      process.stdout.write('.');
      const r = spawnSync(dockerExe(), [
        'exec', 'prism-postgres', 'pg_isready', '-U', pg.dbUser, '-d', pg.dbName,
      ], { stdio: 'pipe' });
      if (r.status === 0) { ready = true; break; }
      sleepMs(1000);
    }
    console.log(ready ? ` ${GR}ready${RS}` : ` ${RD}timeout${RS}`);
    if (!ready) {
      throw new SetupError('postgres did not become ready in 30 seconds', { silent: true });
    }
    pg.usingDocker = true;
    return pg;
  }

  pg.findBinaries();
  if (!pg.psqlPath) {
    err('native PostgreSQL (psql) was not found on this machine.');
    printNativeInstallHelp(pg.dbUser, pg.dbName, { dbPassword: env.pgPassword });
    throw new SetupError('postgres psql missing', { silent: true });
  }

  const conn = pg.canConnect(dbUrl);
  if (conn.ok) {
    ok(`connected to native PostgreSQL (${maskDbUrl(dbUrl)})`);
    if (pg.psqlPath !== 'psql') ok(`using ${pg.psqlPath}`);
    return pg;
  }

  if (pg.pgReachable()) {
    err(`PostgreSQL is accepting connections, but login to ${maskDbUrl(dbUrl)} failed.`);
    if (conn.detail) console.log(`  ${YL}${conn.detail}${RS}`);
    if (process.stdin.isTTY) {
      console.log(`  ${BOLD}Enter the password you already use for PostgreSQL role "${pg.dbUser}"${RS}`);
      console.log('  (it will be saved as DATABASE_URL in backend/.env + .env.local).');
      const recovered = await promptForDatabasePassword(pg, env, dbUrl);
      if (recovered) return pg;
      console.log('');
      err('no matching PostgreSQL password provided.');
    }
    printSqlBootstrapHelp(pg.dbUser, pg.dbName, {
      dbPassword: pg.dbPassword || env.pgPassword,
      psqlPath: pg.psqlPath,
      authFailed: true,
    });
    console.log('');
    console.log(`  ${YL}Then re-run:${RS} pnpm run setup`);
    throw new SetupError('database login failed', { silent: true });
  }

  err(`could not reach PostgreSQL at ${maskDbUrl(dbUrl)}.`);
  if (conn.detail) console.log(`  ${YL}${conn.detail}${RS}`);
  printNativeInstallHelp(pg.dbUser, pg.dbName, { dbPassword: env.pgPassword, psqlPath: pg.psqlPath });
  throw new SetupError('postgres unreachable', { silent: true });
}

module.exports = {
  Postgres,
  ensurePostgres,
  findPgBinary,
  isLocalDatabase,
  testDbUrlFor,
  dockerAvailable,
  dockerRunning,
  printNativeInstallHelp,
  printSqlBootstrapHelp,
};
