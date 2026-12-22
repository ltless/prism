const CY = '\x1b[36m';
const GR = '\x1b[32m';
const YL = '\x1b[33m';
const RD = '\x1b[31m';
const BOLD = '\x1b[1m';
const RS = '\x1b[0m';

function banner(subtitle) {
  console.log('');
  console.log(`${CY}${BOLD}  ██████╗ ██████╗ ██╗███████╗███╗   ███╗${RS}`);
  console.log(`${CY}${BOLD}  ██╔══██╗██╔══██╗██║██╔════╝████╗ ████║${RS}`);
  console.log(`${CY}${BOLD}  ██████╔╝██████╔╝██║███████╗██╔████╔██║${RS}`);
  console.log(`${CY}${BOLD}  ██╔═══╝ ██╔══██╗██║╚════██║██║╚██╔╝██║${RS}`);
  console.log(`${CY}${BOLD}  ██║     ██║  ██║██║███████║██║ ╚═╝ ██║${RS}`);
  console.log(`${CY}${BOLD}  ╚═╝     ╚═╝  ╚═╝╚═╝╚══════╝╚═╝     ╚═╝${RS}`);
  console.log('');
  if (subtitle) {
    console.log(`${CY}  ${subtitle}${RS}`);
    console.log('');
  }
}

function simpleBanner(title) {
  console.log(`${CY}=============================================${RS}`);
  console.log(`${CY}          ${title}             ${RS}`);
  console.log(`${CY}=============================================${RS}`);
  console.log('');
}

function step(n, msg) {
  console.log(`\n${CY}[${n}]${RS} ${BOLD}${msg}${RS}`);
}

function ok(msg) {
  console.log(`  ${GR}✓${RS} ${msg}`);
}

function warn(msg) {
  console.log(`  ${YL}!${RS} ${msg}`);
}

function err(msg) {
  console.log(`  ${RD}✗${RS} ${msg}`);
}

class SetupError extends Error {
  constructor(message, { silent = false } = {}) {
    super(message);
    this.name = 'SetupError';
    this.silent = silent;
  }
}

module.exports = {
  CY,
  GR,
  YL,
  RD,
  BOLD,
  RS,
  banner,
  simpleBanner,
  step,
  ok,
  warn,
  err,
  SetupError,
};
