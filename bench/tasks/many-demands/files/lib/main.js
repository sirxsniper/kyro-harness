'use strict';

const add = require('./add');
const help = require('./help');
const sum = require('./sum');

const commands = { add, help, sum };

// main runs a command and returns the exit code.
function main(args) {
  const [name, ...rest] = args;
  try {
    if (!Object.hasOwn(commands, name || '')) throw new Error(`no command ${name}, see tally help`);
    process.stdout.write(commands[name].run(rest));
    return 0;
  } catch (err) {
    console.error('tally: ' + err.message);
    return 1;
  }
}

module.exports = { main };
