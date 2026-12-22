'use strict';

const { checkDay } = require('./time');

// readOptions takes args apart into the file and the options, each of which
// has a day as its value.
function readOptions(args, known) {
  const out = { files: [] };
  for (let i = 0; i < args.length; i++) {
    const a = args[i];
    if (!a.startsWith('--')) {
      out.files.push(a);
      continue;
    }
    if (!known.includes(a)) throw new Error(`no option ${a}`);
    out[a.slice(2)] = checkDay(args[++i]);
  }
  return out;
}

module.exports = { readOptions };
