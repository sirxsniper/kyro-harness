'use strict';

const fs = require('node:fs');
const { checkDay, span } = require('./time');

// parse reads one line.
function parse(line) {
  const [day, times, project, ...words] = line.trim().split(/\s+/);
  checkDay(day);
  if (!project) throw new Error('there is no project');
  return { day, minutes: span(times), project, words: words.join(' ') };
}

// readEntries returns the entries of a file.
function readEntries(file) {
  return fs.readFileSync(file, 'utf8').trimEnd().split('\n').map(parse);
}

module.exports = { parse, readEntries };
