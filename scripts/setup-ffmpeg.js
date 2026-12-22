#!/usr/bin/env node
/* eslint-disable @typescript-eslint/no-require-imports */

const { simpleBanner } = require('./lib/ui');
const { parseArgs } = require('./lib/util');
const { ensureFfmpeg } = require('./lib/ffmpeg');

function main() {
  simpleBanner('PRISM CROSS-PLATFORM FFMPEG INSTALLER');
  const args = parseArgs();
  const result = ensureFfmpeg({ install: !args.check });
  if (!result.ok) process.exit(1);
}

main();
