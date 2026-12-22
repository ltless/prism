/* eslint-disable @typescript-eslint/no-require-imports */
const fs = require('fs');
const path = require('path');
const crypto = require('crypto');
const { spawnSync } = require('child_process');

const ROOT = path.resolve(__dirname, '..', '..');

// Templates checked out on Windows carry CRLF; regexes using `.` stop at `\r`.
function readText(filePath) {
  return fs.readFileSync(filePath, 'utf8').replace(/\r\n?/g, '\n');
}

// Not anchored: templates embed the marker inside URLs like
// postgresql://prism:replace-with-postgres-password@localhost:5432/prism.
function isPlaceholder(value) {
  return /replace-with/i.test(String(value || '').trim());
}

// base64, strip non-alphanumeric, truncate — matches the .env.example guidance
// ("openssl rand -base64 48 | tr -d '\n/=+' | head -c 64").
function genSecret(len = 64) {
  const raw = crypto.randomBytes(48).toString('base64').replace(/[^A-Za-z0-9]/g, '');
  return raw.slice(0, len);
}

// URL-safe alphanumerics only — avoids quoting issues in URLs and shells.
function genDbPassword() {
  return crypto.randomBytes(32).toString('base64').replace(/[^A-Za-z0-9]/g, '').slice(0, 32);
}

function maskDbUrl(rawUrl) {
  return rawUrl.replace(/(:\/\/[^:@/]+:)[^@]+@/, '$1***@');
}

// Atomics.wait — works on Windows too, unlike shelling out to `sleep`.
function sleepMs(ms) {
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
}

// Parse a postgres connection string without requiring URL support for every
// unusual libpq form. Falls back to safe defaults when parsing fails.
function parseDatabaseUrl(rawUrl) {
  try {
    const u = new URL(rawUrl);
    return {
      url: u,
      username: decodeURIComponent(u.username || '') || 'prism',
      password: decodeURIComponent(u.password || ''),
      hostname: u.hostname || 'localhost',
      port: u.port || '5432',
      database: decodeURIComponent(u.pathname.replace(/^\//, '')) || 'prism',
    };
  } catch {
    return {
      url: null,
      username: 'prism',
      password: '',
      hostname: 'localhost',
      port: '5432',
      database: 'prism',
    };
  }
}

function quoteSqlIdent(ident) {
  return `"${String(ident).replace(/"/g, '""')}"`;
}

function parseArgs(argv = process.argv.slice(2)) {
  const flags = new Set(argv);
  return {
    raw: argv,
    docker: flags.has('--docker'),
    skipFfmpeg: flags.has('--skip-ffmpeg') || flags.has('--no-ffmpeg'),
    skipInstall: flags.has('--skip-install'),
    check: flags.has('--check'),
    help: flags.has('--help') || flags.has('-h'),
  };
}

// Resolve an executable on PATH without shelling out to where/which.
function findOnPath(name) {
  const pathExt = process.platform === 'win32'
    ? (process.env.PATHEXT || '.EXE;.CMD;.BAT;.COM').split(';').filter(Boolean)
    : [''];
  const dirs = (process.env.PATH || '').split(path.delimiter).filter(Boolean);

  for (const dir of dirs) {
    for (const ext of pathExt) {
      const candidate = path.join(dir, name.toLowerCase().endsWith(ext.toLowerCase()) ? name : `${name}${ext}`);
      try {
        if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) return candidate;
      } catch {
        // Ignore unreadable PATH entries.
      }
    }
  }
  return null;
}

function commandWorks(cmd, args = ['--version']) {
  try {
    const result = spawnSync(cmd, args, { stdio: 'pipe' });
    return result.status === 0;
  } catch {
    return false;
  }
}

module.exports = {
  ROOT,
  readText,
  isPlaceholder,
  genSecret,
  genDbPassword,
  maskDbUrl,
  sleepMs,
  parseDatabaseUrl,
  quoteSqlIdent,
  parseArgs,
  findOnPath,
  commandWorks,
};
