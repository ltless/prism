/* eslint-disable @typescript-eslint/no-require-imports */
const { isPlaceholder } = require('./util');

function parseEnvContent(content) {
  const values = {};
  for (const line of String(content || '').replace(/\r\n?/g, '\n').split('\n')) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith('#')) continue;
    const idx = trimmed.indexOf('=');
    if (idx <= 0) continue;
    const key = trimmed.slice(0, idx).trim();
    let value = trimmed.slice(idx + 1).trim();
    if (
      (value.startsWith('"') && value.endsWith('"')) ||
      (value.startsWith("'") && value.endsWith("'"))
    ) {
      value = value.slice(1, -1);
    }
    values[key] = value;
  }
  return values;
}

function usable(value) {
  return Boolean(value) && !isPlaceholder(value);
}

function isHex(value, bytes) {
  return new RegExp(`^[0-9a-fA-F]{${bytes * 2}}$`).test(String(value || ''));
}

// validatePreflight checks the deploy-critical environment without touching the
// database or disk. It returns errors that must block a deploy and warnings
// that are worth reviewing before exposing the instance.
function validatePreflight({ backendEnv = {}, frontendEnv = {} } = {}) {
  const errors = [];
  const warnings = [];
  const b = backendEnv;
  const f = frontendEnv;

  if (!usable(b.JWT_SECRET)) {
    errors.push('backend JWT_SECRET is missing or still a placeholder');
  } else if (b.JWT_SECRET.length < 32) {
    errors.push(`backend JWT_SECRET must be at least 32 bytes (got ${b.JWT_SECRET.length})`);
  }

  if (!usable(f.JWT_SECRET)) {
    errors.push('.env.local JWT_SECRET is missing or still a placeholder');
  } else if (f.JWT_SECRET.length < 32) {
    errors.push(`.env.local JWT_SECRET must be at least 32 bytes (got ${f.JWT_SECRET.length})`);
  }

  if (usable(b.JWT_SECRET) && usable(f.JWT_SECRET) && b.JWT_SECRET !== f.JWT_SECRET) {
    errors.push('JWT_SECRET differs between backend/.env and .env.local (run pnpm setup:env)');
  }

  if (!usable(f.AUTH_SECRET)) {
    errors.push('.env.local AUTH_SECRET is missing or still a placeholder');
  } else if (f.AUTH_SECRET.length < 32) {
    errors.push(`.env.local AUTH_SECRET must be at least 32 bytes (got ${f.AUTH_SECRET.length})`);
  }

  if (!usable(b.DATABASE_URL)) {
    errors.push('backend DATABASE_URL is missing or still a placeholder');
  } else if (!/^postgres(ql)?:\/\//.test(b.DATABASE_URL)) {
    errors.push('backend DATABASE_URL must be a postgresql:// connection string');
  }

  if (!usable(b.ENCRYPTION_MASTER_KEY)) {
    errors.push('backend ENCRYPTION_MASTER_KEY is missing or still a placeholder');
  } else if (!isHex(b.ENCRYPTION_MASTER_KEY, 32)) {
    errors.push('backend ENCRYPTION_MASTER_KEY must be 64 hex characters (32 bytes)');
  }

  if (b.REGISTER_RATE_LIMIT !== undefined && b.REGISTER_RATE_LIMIT !== '') {
    const n = Number(b.REGISTER_RATE_LIMIT);
    if (!Number.isInteger(n) || n < 1) {
      errors.push(`REGISTER_RATE_LIMIT must be a positive integer (got ${b.REGISTER_RATE_LIMIT})`);
    }
  }

  if (b.REQUIRE_INVITE !== 'true') {
    warnings.push(
      `REQUIRE_INVITE=${b.REQUIRE_INVITE || '(unset, defaults true)'} - public registration is open; REGISTER_RATE_LIMIT=${b.REGISTER_RATE_LIMIT || '5'}/15min per IP`,
    );
  } else if (!usable(b.REGISTRATION_INVITE_CODE)) {
    warnings.push('REQUIRE_INVITE=true but REGISTRATION_INVITE_CODE is empty - nobody can register');
  }

  if (b.COOKIE_SECURE !== 'true') {
    warnings.push('COOKIE_SECURE is not true - set it when TLS terminates at a reverse proxy');
  }

  if (b.TRUST_PROXY !== 'true') {
    warnings.push('TRUST_PROXY is not true - behind a reverse proxy, per-IP rate limits see the proxy IP');
  }

  return { ok: errors.length === 0, errors, warnings };
}

module.exports = {
  parseEnvContent,
  validatePreflight,
};
