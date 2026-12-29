import { createRequire } from 'node:module';
import { describe, it, expect } from 'vitest';

const require = createRequire(import.meta.url);
const { parseEnvContent, validatePreflight } = require('../preflight');

const JWT = 'a'.repeat(48);
const AUTH = 'b'.repeat(48);
const KEY = '0123456789abcdef'.repeat(4);

function validEnv() {
  return {
    backendEnv: {
      JWT_SECRET: JWT,
      DATABASE_URL: 'postgresql://prism:pw@localhost:5432/prism',
      ENCRYPTION_MASTER_KEY: KEY,
      REQUIRE_INVITE: 'true',
      REGISTRATION_INVITE_CODE: 'invite-me',
      COOKIE_SECURE: 'true',
      TRUST_PROXY: 'true',
    },
    frontendEnv: {
      JWT_SECRET: JWT,
      AUTH_SECRET: AUTH,
    },
  };
}

describe('parseEnvContent', () => {
  it('parses key/value lines while ignoring comments and surrounding quotes', () => {
    const parsed = parseEnvContent(`
# comment
JWT_SECRET="abc"
DATABASE_URL=postgresql://u:p@h/db

EMPTY=
`);
    expect(parsed).toEqual({
      JWT_SECRET: 'abc',
      DATABASE_URL: 'postgresql://u:p@h/db',
      EMPTY: '',
    });
  });
});

describe('validatePreflight', () => {
  it('accepts a complete locked-down production config', () => {
    const result = validatePreflight(validEnv());
    expect(result.errors).toEqual([]);
    expect(result.warnings).toEqual([]);
    expect(result.ok).toBe(true);
  });

  it('rejects missing, placeholder, short or mismatched secrets', () => {
    const env = validEnv();
    env.backendEnv.ENCRYPTION_MASTER_KEY = 'not-64-hex';
    env.backendEnv.DATABASE_URL = '';
    env.frontendEnv.AUTH_SECRET = 'short';
    env.frontendEnv.JWT_SECRET = 'c'.repeat(48);

    const result = validatePreflight(env);
    expect(result.ok).toBe(false);
    expect(result.errors.join('\n')).toMatch(/ENCRYPTION_MASTER_KEY/);
    expect(result.errors.join('\n')).toMatch(/DATABASE_URL/);
    expect(result.errors.join('\n')).toMatch(/AUTH_SECRET/);
    // Both JWT secrets are usable and differ, so the mismatch is reported too.
    expect(result.errors.join('\n')).toMatch(/differs between/);

    const placeholder = validEnv();
    placeholder.backendEnv.JWT_SECRET = 'replace-with-same-secret-as-frontend';
    placeholder.frontendEnv.JWT_SECRET = placeholder.backendEnv.JWT_SECRET;
    const placeholderResult = validatePreflight(placeholder);
    expect(placeholderResult.ok).toBe(false);
    expect(placeholderResult.errors.join('\n')).toMatch(/backend JWT_SECRET.*placeholder/);
  });

  it('warns about open registration, missing invite code and proxy flags', () => {
    const open = validEnv();
    open.backendEnv.REQUIRE_INVITE = 'false';
    open.backendEnv.REGISTER_RATE_LIMIT = '5';
    open.backendEnv.COOKIE_SECURE = 'false';
    open.backendEnv.TRUST_PROXY = 'false';
    const openResult = validatePreflight(open);
    expect(openResult.ok).toBe(true);
    expect(openResult.warnings.join('\n')).toMatch(/public registration is open/);
    expect(openResult.warnings.join('\n')).toMatch(/REGISTER_RATE_LIMIT=5/);
    expect(openResult.warnings.join('\n')).toMatch(/COOKIE_SECURE/);
    expect(openResult.warnings.join('\n')).toMatch(/TRUST_PROXY/);

    const noCode = validEnv();
    noCode.backendEnv.REGISTRATION_INVITE_CODE = '';
    expect(validatePreflight(noCode).warnings.join('\n')).toMatch(/nobody can register/);
  });

  it('rejects a non-positive or non-integer REGISTER_RATE_LIMIT', () => {
    for (const bad of ['0', '-2', '1.5', 'abc']) {
      const env = validEnv();
      env.backendEnv.REGISTER_RATE_LIMIT = bad;
      const result = validatePreflight(env);
      expect(result.ok).toBe(false);
      expect(result.errors.join('\n')).toMatch(/REGISTER_RATE_LIMIT/);
    }
  });
});
