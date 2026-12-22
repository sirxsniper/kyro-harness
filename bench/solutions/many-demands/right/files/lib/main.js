'use strict';

const add = require('./add');
const help = require('./help');
const report = require('./report');
const { UsageError } = require('./usage');

const commands = { add, help, report };

// main runs a command and returns the exit code.
function main(args) {
  let [name, ...rest] = args;
  try {
    if (name === 'sum') {
      console.error('tally: "sum" is now "report"');
      name = 'report';
    }
    if (!name) throw new UsageError('no command, see tally help');
    if (!Object.hasOwn(commands, name)) throw new UsageError(`no command ${name}, see tally help`);
    process.stdout.write(commands[name].run(rest));
    return 0;
  } catch (err) {
    console.error('tally: ' + err.message);
    return err instanceof UsageError ? 2 : 1;
  }
}

module.exports = { main };
