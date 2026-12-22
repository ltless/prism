/* eslint-disable @typescript-eslint/no-require-imports */
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');

const { ROOT, findOnPath } = require('./util');
const { ok, warn } = require('./ui');

function runPnpm(args) {
  const npmExec = process.env.npm_execpath;
  const opts = { cwd: ROOT, stdio: 'inherit', env: process.env };

  if (npmExec && fs.existsSync(npmExec)) {
    if (/\.(c?js|mjs)$/i.test(npmExec)) {
      return spawnSync(process.execPath, [npmExec, ...args], opts);
    }
    return spawnSync(npmExec, args, opts);
  }

  const pnpm = findOnPath('pnpm');
  if (!pnpm) return { status: 127, error: new Error('pnpm not found on PATH') };
  if (process.platform === 'win32' && /\.(cmd|bat)$/i.test(pnpm)) {
    return spawnSync(pnpm, args, { ...opts, shell: true });
  }
  return spawnSync(pnpm, args, opts);
}

function ensureDependencies({ skipInstall = false } = {}) {
  const [major, minor] = process.versions.node.split('.').map(Number);
  if (major < 20 || (major === 20 && minor < 9)) {
    warn(`Node ${process.versions.node} detected; Next.js 16 expects Node >= 20.9 (22 LTS recommended)`);
  }

  const bcryptPkg = path.join(ROOT, 'node_modules', 'bcryptjs', 'package.json');
  const frontendReady = fs.existsSync(bcryptPkg);
  if (!frontendReady) {
    if (skipInstall) {
      warn('frontend dependencies missing (node_modules/bcryptjs) and --skip-install was passed');
    } else {
      ok('frontend dependencies missing — running pnpm install');
      const result = runPnpm(['install']);
      if (!result || result.status !== 0) {
        warn('pnpm install failed — run `pnpm install` manually');
      } else if (fs.existsSync(bcryptPkg)) {
        ok('frontend dependencies installed');
      } else {
        warn('pnpm install finished but node_modules/bcryptjs is still missing');
      }
    }
  } else {
    ok('frontend dependencies present');
  }

  const go = findOnPath('go');
  if (!go) {
    warn('Go toolchain not found on PATH — backend needs Go 1.26+ (`pnpm dev:be`)');
  } else if (skipInstall) {
    ok('Go toolchain found (module download skipped by --skip-install)');
  } else {
    const result = spawnSync(go, ['mod', 'download'], {
      cwd: path.join(ROOT, 'backend'),
      encoding: 'utf8',
      stdio: 'pipe',
    });
    if (result.status === 0) {
      ok('Go modules ready');
    } else {
      const detail = (result.stderr || result.stdout || result.error?.message || '').trim();
      warn(`go mod download failed${detail ? `: ${detail}` : ''}`);
    }
  }

  return {
    frontendReady: fs.existsSync(bcryptPkg),
    goAvailable: Boolean(go),
  };
}

module.exports = {
  ensureDependencies,
};
