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
  const out = [];
  fs.readFileSync(file, 'utf8').split('\n').forEach((line, i) => {
    if (/^\s*(#|$)/.test(line)) return;
    try {
      out.push(parse(line));
    } catch (err) {
      throw new Error(`${file}:${i + 1}: ${err.message}`);
    }
  });
  return out;
}

module.exports = { parse, readEntries };
