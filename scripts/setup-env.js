#!/usr/bin/env node
/* eslint-disable @typescript-eslint/no-require-imports */

const { simpleBanner, ok, YL, RS } = require('./lib/ui');
const { runEnvSetup } = require('./lib/env');

function main() {
  simpleBanner('PRISM ENV SETUP HELPER');
  console.log(`${YL}[!]${RS} generating/reconciling AUTH_SECRET, shared JWT_SECRET, ENCRYPTION_MASTER_KEY, and DATABASE_URL`);
  console.log('');

  const result = runEnvSetup();
  if (!result.ok) process.exit(1);

  console.log('');
  ok('env setup done. JWT_SECRET matches across frontend + backend.');
  console.log(`${YL}    .env.local and backend/.env are gitignored — never committed.${RS}`);
  console.log(`${YL}    Re-run anytime; existing real secrets are preserved.${RS}`);
}

main();
