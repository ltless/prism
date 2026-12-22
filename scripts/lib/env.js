/* eslint-disable @typescript-eslint/no-require-imports */
const fs = require('fs');
const path = require('path');
const crypto = require('crypto');

const { ROOT, readText, isPlaceholder, genSecret, genDbPassword, parseDatabaseUrl } = require('./util');
const { ok, err } = require('./ui');

function fillPlaceholders(content, secretFor) {
  return content.split('\n').map((line) => {
    const m = line.match(/^([A-Z_]+)=(.*)$/);
    if (!m) return line;
    if (!isPlaceholder(m[2])) return line;
    const secret = secretFor(m[1]);
    return secret ? `${m[1]}=${secret}` : line;
  }).join('\n');
}

function ensureEnvFile(target, template, secretFor, label) {
  const tplPath = path.join(ROOT, template);
  const tgtPath = path.join(ROOT, target);
  if (!fs.existsSync(tplPath)) {
    err(`template missing: ${template}`);
    return { ok: false, changed: false };
  }
  if (fs.existsSync(tgtPath)) {
    const existing = readText(tgtPath);
    const filled = fillPlaceholders(existing, secretFor);
    if (filled !== existing) {
      fs.writeFileSync(tgtPath, filled);
      ok(`updated ${label} (${target})`);
      return { ok: true, changed: true };
    }
    // "unchanged" is not the same as "configured" — say so honestly, so a
    // leftover placeholder doesn't masquerade as a finished setup.
    const leftover = filled.split('\n')
      .filter((l) => { const m = l.match(/^([A-Z_]+)=(.*)$/); return m && isPlaceholder(m[2]); })
      .map((l) => l.split('=')[0]);
    if (leftover.length) {
      err(`${label}: ${leftover.join(', ')} still placeholder in ${target} — fill manually`);
      return { ok: false, changed: false, leftover };
    }
    ok(`${label} already configured (${target})`);
    return { ok: true, changed: false };
  }
  const content = readText(tplPath);
  fs.writeFileSync(tgtPath, fillPlaceholders(content, secretFor));
  ok(`created ${label} (${target})`);
  return { ok: true, changed: true, created: true };
}

function readEnvValue(relPath, key) {
  const p = path.join(ROOT, relPath);
  if (!fs.existsSync(p)) return '';
  const m = readText(p).match(new RegExp(`^${key}=(.*)$`, 'm'));
  const value = m ? m[1].trim() : '';
  return value && !isPlaceholder(value) ? value : '';
}

function forceEnvValue(relPath, key, value) {
  const p = path.join(ROOT, relPath);
  if (!fs.existsSync(p)) return false;
  const content = readText(p);
  const re = new RegExp(`^${key}=.*$`, 'm');
  const next = re.test(content) ? content.replace(re, `${key}=${value}`) : `${content.trimEnd()}\n${key}=${value}\n`;
  if (next === content) return false;
  fs.writeFileSync(p, next);
  return true;
}

// Keep any real existing DATABASE_URL (including custom hosts/ports). Only
// replace the old committed dev password so existing local databases keep
// working on re-runs.
function resolveDatabaseConfig() {
  const envPath = path.join(ROOT, 'backend/.env');
  const randomPassword = genDbPassword();

  if (fs.existsSync(envPath)) {
    const m = readText(envPath).match(/^DATABASE_URL=(.*)$/m);
    const existingUrl = m ? m[1].trim() : '';
    if (existingUrl && !isPlaceholder(existingUrl)) {
      const parsed = parseDatabaseUrl(existingUrl);
      if (parsed.username === 'prism' && parsed.password === 'prism_dev_2024') {
        return {
          dbUrl: `postgresql://prism:${randomPassword}@localhost:5432/prism`,
          pgPassword: randomPassword,
          replacedLegacy: true,
        };
      }
      return {
        dbUrl: existingUrl,
        pgPassword: parsed.password || randomPassword,
        replacedLegacy: false,
      };
    }
  }

  return {
    dbUrl: `postgresql://prism:${randomPassword}@localhost:5432/prism`,
    pgPassword: randomPassword,
    replacedLegacy: false,
  };
}

function writeNewBackendEnv(jwtSecret, dbUrl, encKey) {
  const envPath = path.join(ROOT, 'backend/.env');
  const tplPath = path.join(ROOT, 'backend/.env.example');
  if (fs.existsSync(tplPath)) {
    const filled = fillPlaceholders(readText(tplPath), (key) => {
      if (key === 'JWT_SECRET') return jwtSecret;
      if (key === 'DATABASE_URL') return dbUrl;
      if (key === 'ENCRYPTION_MASTER_KEY') return encKey;
      return null;
    });
    fs.writeFileSync(envPath, filled);
    ok('created backend/.env');
    return;
  }
  const defaultContent = [
    `JWT_SECRET=${jwtSecret}`,
    'REQUIRE_INVITE=false',
    'SIDECAR_URL=http://127.0.0.1:8081',
    '',
    '# PostgreSQL',
    `DATABASE_URL=${dbUrl}`,
    '',
    `ENCRYPTION_MASTER_KEY=${encKey}`,
    '',
  ].join('\n');
  fs.writeFileSync(envPath, defaultContent);
  ok('created backend/.env');
}

function ensureBackendEnv(jwtSecret, dbUrl, encKey) {
  const envPath = path.join(ROOT, 'backend/.env');

  if (!fs.existsSync(envPath)) {
    writeNewBackendEnv(jwtSecret, dbUrl, encKey);
    return { ok: true, changed: true, created: true };
  }

  let content = readText(envPath);
  const changes = [];

  const jwtMatch = content.match(/^JWT_SECRET=(.*)$/m);
  if (!jwtMatch) {
    content = `${content.trimEnd()}\nJWT_SECRET=${jwtSecret}\n`;
    changes.push('added JWT_SECRET');
  } else if (!jwtMatch[1].trim() || isPlaceholder(jwtMatch[1])) {
    content = content.replace(/^JWT_SECRET=.*$/m, `JWT_SECRET=${jwtSecret}`);
    changes.push('updated JWT_SECRET');
  }

  const encMatch = content.match(/^ENCRYPTION_MASTER_KEY=(.*)$/m);
  if (!encMatch) {
    content = `${content.trimEnd()}\nENCRYPTION_MASTER_KEY=${encKey}\n`;
    changes.push('added ENCRYPTION_MASTER_KEY');
  } else if (!encMatch[1].trim() || isPlaceholder(encMatch[1])) {
    content = content.replace(/^ENCRYPTION_MASTER_KEY=.*$/m, `ENCRYPTION_MASTER_KEY=${encKey}`);
    changes.push('updated ENCRYPTION_MASTER_KEY');
  }

  const dbMatch = content.match(/^DATABASE_URL=(.*)$/m);
  if (!dbMatch) {
    content = `${content.trimEnd()}\n\n# PostgreSQL\nDATABASE_URL=${dbUrl}\n`;
    changes.push('added DATABASE_URL');
  } else {
    const curVal = dbMatch[1].trim();
    const isLegacyDev = /^postgresql:\/\/prism:prism_dev_2024@/.test(curVal);
    if (!curVal || isPlaceholder(curVal) || isLegacyDev) {
      content = content.replace(/^DATABASE_URL=.*$/m, `DATABASE_URL=${dbUrl}`);
      changes.push(isLegacyDev ? 'replaced old dev password in DATABASE_URL' : 'updated DATABASE_URL');
    }
  }

  if (changes.length > 0) {
    fs.writeFileSync(envPath, content);
    ok(`updated backend/.env (${changes.join(', ')})`);
    return { ok: true, changed: true };
  }
  ok('backend/.env already configured');
  return { ok: true, changed: false };
}

// Generate/reconcile .env.local and backend/.env. Returns the actual values
// read back from disk so subsequent steps (Docker compose, schema, admin) use
// the same secrets even when real secrets already existed.
function runEnvSetup() {
  const authSecret = genSecret(64);
  const jwtSecret = readEnvValue('backend/.env', 'JWT_SECRET')
    || readEnvValue('.env.local', 'JWT_SECRET')
    || genSecret(64);
  const { dbUrl, pgPassword } = resolveDatabaseConfig();
  const encKey = crypto.randomBytes(32).toString('hex');

  const frontend = ensureEnvFile('.env.local', '.env.example', (key) => {
    if (key === 'AUTH_SECRET') return authSecret;
    if (key === 'JWT_SECRET') return jwtSecret;
    if (key === 'DATABASE_URL') return dbUrl;
    return null;
  }, 'frontend');

  const backend = ensureBackendEnv(jwtSecret, dbUrl, encKey);

  forceEnvValue('.env.local', 'JWT_SECRET', jwtSecret);
  forceEnvValue('backend/.env', 'JWT_SECRET', jwtSecret);

  const sharedJwt = readEnvValue('backend/.env', 'JWT_SECRET');
  if (!sharedJwt || readEnvValue('.env.local', 'JWT_SECRET') !== sharedJwt) {
    err('JWT_SECRET could not be reconciled across .env.local and backend/.env — set it manually');
    return { ok: false };
  }
  ok('JWT_SECRET matches across frontend + backend');

  const resolvedDbUrl = readEnvValue('backend/.env', 'DATABASE_URL') || dbUrl;
  const parsed = parseDatabaseUrl(resolvedDbUrl);
  return {
    ok: frontend.ok && backend.ok,
    authSecret: readEnvValue('.env.local', 'AUTH_SECRET') || authSecret,
    jwtSecret: sharedJwt,
    encKey: readEnvValue('backend/.env', 'ENCRYPTION_MASTER_KEY') || encKey,
    dbUrl: resolvedDbUrl,
    pgPassword: parsed.password || pgPassword,
  };
}

module.exports = {
  fillPlaceholders,
  ensureEnvFile,
  readEnvValue,
  forceEnvValue,
  resolveDatabaseConfig,
  ensureBackendEnv,
  runEnvSetup,
};
