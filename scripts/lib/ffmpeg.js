/* eslint-disable @typescript-eslint/no-require-imports */
const { spawnSync } = require('child_process');

const { findOnPath } = require('./util');
const { ok, warn, err } = require('./ui');

function ffmpegAvailable() {
  try {
    const result = spawnSync('ffmpeg', ['-version'], { stdio: 'pipe' });
    return result.status === 0;
  } catch {
    return false;
  }
}

function runInstall(exe, args) {
  try {
    const result = spawnSync(exe, args, { stdio: 'inherit', env: process.env });
    return result.status === 0;
  } catch {
    return false;
  }
}

function installWindows() {
  const winget = findOnPath('winget');
  if (winget) {
    console.log('  installing FFmpeg via winget (Gyan.FFmpeg)...');
    const installed = runInstall(winget, [
      'install',
      '--id', 'Gyan.FFmpeg',
      '--exact',
      '--silent',
      '--accept-package-agreements',
      '--accept-source-agreements',
    ]);
    if (installed) return { ok: true, needsRestart: !ffmpegAvailable() };
  }

  const fallbacks = [
    { cmd: 'choco', args: ['install', 'ffmpeg', '-y'] },
    { cmd: 'scoop', args: ['install', 'ffmpeg'] },
  ];
  for (const { cmd, args } of fallbacks) {
    const exe = findOnPath(cmd);
    if (!exe) continue;
    console.log(`  installing FFmpeg via ${cmd}...`);
    if (runInstall(exe, args)) return { ok: true, needsRestart: !ffmpegAvailable() };
  }
  return { ok: false, error: 'winget/choco/scoop unavailable or install failed' };
}

function installMac() {
  const brew = findOnPath('brew');
  if (!brew) return { ok: false, error: 'Homebrew not found (https://brew.sh)' };
  console.log('  installing FFmpeg via Homebrew...');
  const installed = runInstall(brew, ['install', 'ffmpeg']);
  return installed ? { ok: true, needsRestart: !ffmpegAvailable() } : { ok: false, error: 'brew install ffmpeg failed' };
}

function installLinux() {
  const managers = [
    { cmd: 'apt-get', update: ['update'], install: ['install', '-y', 'ffmpeg'] },
    { cmd: 'dnf', install: ['install', '-y', 'ffmpeg'] },
    { cmd: 'yum', install: ['install', '-y', 'ffmpeg'] },
    { cmd: 'pacman', install: ['-S', '--noconfirm', '--needed', 'ffmpeg'] },
    { cmd: 'zypper', install: ['--non-interactive', 'install', 'ffmpeg'] },
    { cmd: 'apk', install: ['add', '--no-cache', 'ffmpeg'] },
  ];

  const isRoot = typeof process.getuid === 'function' && process.getuid() === 0;
  const sudo = isRoot ? null : findOnPath('sudo');

  for (const mgr of managers) {
    const exe = findOnPath(mgr.cmd);
    if (!exe) continue;
    if (!isRoot && !sudo) {
      warn(`found ${mgr.cmd} but sudo is not available; run setup with elevated permissions`);
      continue;
    }
    console.log(`  found package manager '${mgr.cmd}' — installing FFmpeg...`);
    const run = (args) => (sudo ? runInstall(sudo, [exe, ...args]) : runInstall(exe, args));
    if (mgr.update) {
      // A stale index is not fatal if packages are already cached.
      run(mgr.update);
    }
    if (run(mgr.install)) {
      return { ok: true, needsRestart: !ffmpegAvailable() };
    }
  }
  return { ok: false, error: 'no supported package manager succeeded' };
}

// Ensure FFmpeg is available, installing it via the platform package manager
// when missing. Returns { ok, alreadyInstalled, installed, needsRestart, error }.
function ensureFfmpeg({ install = true } = {}) {
  if (ffmpegAvailable()) {
    ok('FFmpeg is already installed');
    return { ok: true, alreadyInstalled: true, installed: false };
  }

  if (!install) {
    warn('FFmpeg not found on PATH (optional: video/HEIC thumbnails need it)');
    return { ok: false, skipped: true };
  }

  warn('FFmpeg not found on PATH — attempting to install it (needed for video/HEIC thumbnails)');

  let result;
  if (process.platform === 'win32') {
    result = installWindows();
  } else if (process.platform === 'darwin') {
    result = installMac();
  } else if (process.platform === 'linux') {
    result = installLinux();
  } else {
    result = { ok: false, error: `unsupported platform: ${process.platform}` };
  }

  if (result.ok) {
    if (result.needsRestart) {
      ok('FFmpeg installed — restart your terminal so PATH picks it up');
    } else {
      ok('FFmpeg installed');
    }
    return { ok: true, alreadyInstalled: false, installed: true, needsRestart: Boolean(result.needsRestart) };
  }

  err(`could not install FFmpeg${result.error ? ` (${result.error})` : ''}.`);
  console.log('    install it manually and re-run `pnpm run setup:ffmpeg` (optional: only video/HEIC thumbnails need it).');
  return { ok: false, alreadyInstalled: false, installed: false, error: result.error };
}

module.exports = {
  ffmpegAvailable,
  ensureFfmpeg,
};
