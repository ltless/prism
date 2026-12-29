/* eslint-disable @typescript-eslint/no-require-imports */
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');

const { ROOT } = require('./lib/util');
const { parseEnvContent, validatePreflight } = require('./lib/preflight');
const { Postgres } = require('./lib/postgres');
const { ok, warn, err } = require('./lib/ui');

function readEnvFile(relPath) {
  const fullPath = path.join(ROOT, relPath);
  if (!fs.existsSync(fullPath)) return null;
  return parseEnvContent(fs.readFileSync(fullPath, 'utf8'));
}

function main() {
  const args = new Set(process.argv.slice(2));
  const verifyStorage = args.has('--verify-storage');
  const backendEnv = readEnvFile('backend/.env');
  const frontendEnv = readEnvFile('.env.local');

  if (!backendEnv) err('backend/.env not found (run pnpm setup:env)');
  if (!frontendEnv) err('.env.local not found (run pnpm setup:env)');
  if (!backendEnv || !frontendEnv) {
    process.exit(1);
  }

  const result = validatePreflight({ backendEnv, frontendEnv });
  for (const message of result.warnings) warn(message);
  for (const message of result.errors) err(message);
  if (result.ok) ok('environment config valid');

  // Storage path check (relative paths resolve from backend/, matching config.Load).
  const rawStorage = backendEnv.STORAGE_PATH || '../storage/users';
  const storagePath = path.resolve(path.join(ROOT, 'backend'), rawStorage);
  if (fs.existsSync(storagePath) && fs.statSync(storagePath).isDirectory()) {
    ok(`storage path exists: ${storagePath}`);
  } else {
    warn(`storage path does not exist yet: ${storagePath}`);
  }

  // Database reachability check via psql (same binary discovery as setup).
  let dbOk = false;
  if (result.ok) {
    const pg = new Postgres(backendEnv.DATABASE_URL);
    pg.findBinaries();
    if (!pg.psqlPath) {
      err('psql binary not found; install PostgreSQL client tools to run preflight DB check');
    } else {
      const conn = pg.canConnect();
      if (conn.ok) {
        ok('database reachable');
        dbOk = true;
      } else {
        err(`database unreachable: ${conn.detail || conn.reason}`);
      }
    }
  }

  let storageOk = true;
  if (verifyStorage) {
    const verify = spawnSync('go', ['run', './cmd/verify-backup'], {
      cwd: path.join(ROOT, 'backend'),
      stdio: 'inherit',
    });
    storageOk = verify.status === 0;
    if (storageOk) ok('backup/storage verification passed');
    else err('verify-backup failed - do not deploy with an unverified storage tree/key');
  }

  const success = result.ok && dbOk && storageOk;
  if (!success) {
    console.log('\npreflight failed; fix the errors above before deploying.');
    process.exit(1);
  }
  console.log('\npreflight passed. Remember to take and verify backups before migrations/key rotation.');
}

main();
