'use strict';

const { readEntries } = require('./entries');
const { readOptions } = require('./options');

const line = (name, minutes) => name.padEnd(10) + (minutes + 'm').padStart(5) + '\n';

// run prints the time spent on each project.
function run(args) {
  const { files, from, to } = readOptions(args, ['--from', '--to']);
  if (files.length !== 1) throw new Error('sum needs one file');
  const byProject = new Map();
  let total = 0;
  for (const e of readEntries(files[0])) {
    if ((from && e.day < from) || (to && e.day >= to)) continue;
    byProject.set(e.project, (byProject.get(e.project) || 0) + e.minutes);
    total += e.minutes;
  }
  const names = [...byProject.keys()].sort();
  return names.map((n) => line(n, byProject.get(n))).join('') + line('total', total);
}

module.exports = { run };
