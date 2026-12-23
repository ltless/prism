/* eslint-disable @typescript-eslint/no-require-imports */
const readline = require('readline');
const { Writable } = require('stream');

// Custom output stream so password prompts can mute readline's echo while
// keeping normal line editing (backspace/arrows) working.
function createPromptOutput() {
  const state = { muted: false };
  const output = new Writable({
    write(chunk, _encoding, callback) {
      if (!state.muted) process.stdout.write(chunk);
      callback();
    },
  });
  output.isTTY = Boolean(process.stdout.isTTY);
  output.columns = process.stdout.columns || 80;
  output.rows = process.stdout.rows || 24;
  return { output, state };
}

function createPrompt() {
  const { output, state } = createPromptOutput();
  const rl = readline.createInterface({ input: process.stdin, output, terminal: true });
  return { rl, state };
}

function ask(rl, question, defaultValue) {
  const hint = defaultValue ? ` \x1b[33m(${defaultValue})\x1b[0m` : '';
  return new Promise((resolve) => {
    rl.question(`  ${question}${hint}: `, (answer) => {
      resolve(answer.trim() || defaultValue || '');
    });
  });
}

function askSecret(rl, promptText, state) {
  return new Promise((resolve) => {
    process.stdout.write(`  ${promptText}: `);
    state.muted = true;
    rl.question('', (answer) => {
      state.muted = false;
      process.stdout.write('\n');
      resolve(answer);
    });
  });
}

module.exports = {
  createPrompt,
  ask,
  askSecret,
};
