'use strict';

const { checkDay } = require('./time');
const { UsageError } = require('./usage');

// readOptions takes args apart into the file and the options. Those in days
// have a day as their value, those in flags have none.
function readOptions(args, days, flags) {
  const out = { files: [] };
  for (let i = 0; i < args.length; i++) {
    const a = args[i];
    if (!a.startsWith('--')) {
      out.files.push(a);
    } else if (flags.includes(a)) {
      out[a.slice(2)] = true;
    } else if (!days.includes(a)) {
      throw new UsageError(`no option ${a}`);
    } else if (++i === args.length) {
      throw new UsageError(`${a} needs a day`);
    } else {
      try {
        out[a.slice(2)] = checkDay(args[i]);
      } catch (err) {
        throw new UsageError(`${a}: ${err.message}`);
      }
    }
  }
  return out;
}

module.exports = { readOptions };
