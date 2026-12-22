'use strict';

const fs = require('node:fs');
const { parse } = require('./entries');

// run writes a line at the end of a file.
function run(args) {
  const [file, ...words] = args;
  if (words.length < 3) throw new Error('add needs FILE DAY FROM-TO PROJECT');
  const line = words.join(' ');
  parse(line);
  const old = fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : '';
  fs.appendFileSync(file, (old && !old.endsWith('\n') ? '\n' : '') + line + '\n');
  return '';
}

module.exports = { run };
