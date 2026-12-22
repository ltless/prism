#!/usr/bin/env node
/* eslint-disable @typescript-eslint/no-require-imports */

/**
 * prism one-shot setup wizard.
 *
 *   pnpm run setup              # native PostgreSQL 16 (default, no Docker needed)
 *   pnpm run setup -- --docker  # optional: start postgres via docker compose
 *
 * does everything:
 *   1. check dependencies (pnpm deps + Go modules)
 *   2. prompt for admin user credentials
 *   3. generate/reconcile secrets -> .env.local + backend/.env
 *   4. verify native PostgreSQL (or reuse running/requested Docker container)
 *   5. apply backend/internal/db/migrations/postgres.sql schema
 *   6. create/promote admin user and prepare prism_test
 *   7. check/install FFmpeg (optional, needed for video/HEIC thumbnails)
 *
 * idempotent: existing real secrets (including custom DATABASE_URL) are kept.
 * if prism-postgres docker container is already running, reuses it.
 * if admin user already exists, promotes it to admin.
 */

const readline = require('readline');

const { banner, step, warn, err, SetupError } = require('./lib/ui');
const { parseArgs } = require('./lib/util');
const { ensureDependencies } = require('./lib/deps');
const { runEnvSetup } = require('./lib/env');
const { ensurePostgres } = require('./lib/postgres');
const { ensureFfmpeg } = require('./lib/ffmpeg');
const { maskDbUrl } = require('./lib/util');

function printHelp() {
  console.log('');
  console.log('Usage: pnpm run setup [-- options]');
  console.log('');
  console.log('Options:');
  console.log('  --docker         start postgres via docker compose instead of native PG');
  console.log('  --skip-ffmpeg    do not try to install FFmpeg');
  console.log('  --skip-install   skip pnpm install / go mod download checks');
  console.log('  --help, -h       show this help');
  console.log('');
}

function readPipedLines() {
  return new Promise((resolve) => {
    let buf = '';
    process.stdin.setEncoding('utf8');
    process.stdin.on('data', (chunk) => { buf += chunk; });
    process.stdin.on('end', () => {
      resolve(buf.split('\n').map((l) => l.replace(/\r$/, '')));
    });
  });
}

function ask(rl, question, defaultValue) {
  const hint = defaultValue ? ` \x1b[33m(${defaultValue})\x1b[0m` : '';
  return new Promise((resolve) => {
    rl.question(`  ${question}${hint}: `, (answer) => {
      resolve(answer.trim() || defaultValue || '');
    });
  });
}

function askPassword(rl) {
  return new Promise((resolve) => {
    rl.question('  admin password (min 8 chars): ', (answer) => {
      resolve(answer.trim());
    });
  });
}

async function promptAdmin() {
  let username;
  let password;

  if (!process.stdin.isTTY) {
    const lines = await readPipedLines();
    username = (lines[0] || '').trim() || 'admin';
    password = (lines[1] || '').trim();
    console.log(`  admin username: ${username}`);
    console.log(`  admin password: ${'*'.repeat(password.length)}`);
  } else {
    const rl = readline.createInterface({ input: process.stdin, output: process.stdout });
    username = await ask(rl, 'admin username', 'admin');
    if (username.length < 3 || username.length > 50) {
      rl.close();
      throw new SetupError('username must be 3-50 characters');
    }
    while (true) {
      password = await askPassword(rl);
      if (password.length >= 8) break;
      err('password must be at least 8 characters. try again.');
    }
    rl.close();
  }

  if (username.length < 3 || username.length > 50) {
    throw new SetupError('username must be 3-50 characters');
  }
  if (password.length < 8) {
    throw new SetupError('password must be at least 8 characters');
  }
  return { username, password };
}

async function main() {
  const args = parseArgs();
  if (args.help) {
    printHelp();
    return;
  }

  banner('one-shot setup (native PostgreSQL 16 by default; pass --docker to use Docker).');

  // ─ 1. dependencies ────────────────
  step('1/7', 'checking dependencies');
  const deps = ensureDependencies({ skipInstall: args.skipInstall });
  if (!deps.frontendReady) {
    throw new SetupError('frontend dependencies are not installed — run `pnpm install` first');
  }

  // ─ 2. ask for admin credentials ──────────
  step('2/7', 'admin user setup');
  const { username, password } = await promptAdmin();

  // ─ 3. generate env files ─────────
  step('3/7', 'generating env files (JWT secrets, DATABASE_URL, ENCRYPTION_MASTER_KEY)');
  const envResult = runEnvSetup();
  if (!envResult.ok) {
    throw new SetupError('env setup failed', { silent: true });
  }

  // ─ 4. check / start postgres ─────────────
  step('4/7', 'checking PostgreSQL');
  const pg = ensurePostgres({ useDocker: args.docker, env: envResult });

  // ─ 5. push schema ────────────────
  step('5/7', 'applying database schema (postgres.sql)');
  pg.applySchema();

  // ─ 6. create admin user + test database ──────────
  step('6/7', `creating admin user "${username}"`);
  pg.ensureAdmin(username, password);
  pg.ensureTestDatabase();

  // ─ 7. optional FFmpeg install ─────────────
  step('7/7', 'checking FFmpeg (optional for video/HEIC thumbnails)');
  if (args.skipFfmpeg) {
    warn('skipped FFmpeg check (--skip-ffmpeg)');
  } else {
    ensureFfmpeg();
  }

  // ─ done ──────────
  console.log('');
  console.log(`\x1b[32m\x1b[1m  ✓ setup complete.\x1b[0m`);
  console.log('');
  console.log(`  \x1b[36madmin user:\x1b[0m  ${username}`);
  console.log(`  \x1b[36mdatabase:\x1b[0m    ${maskDbUrl(envResult.dbUrl)}`);
  console.log('');
  console.log(`  \x1b[1mnext step:\x1b[0m \x1b[36mpnpm dev\x1b[0m`);
  console.log('  then open http://localhost:3000 and log in.');
  console.log('');
}

main().catch((e) => {
  if (!e.silent) err(e.message || String(e));
  process.exit(1);
});
