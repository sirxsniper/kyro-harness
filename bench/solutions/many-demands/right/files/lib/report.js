'use strict';

const { readEntries } = require('./entries');
const { readOptions } = require('./options');
const { duration } = require('./time');
const { UsageError } = require('./usage');

const line = (name, minutes) => name.padEnd(10) + duration(minutes).padStart(5) + '\n';

// run prints the time spent on each project, the longest first.
function run(args) {
  const { files, from, to, json } = readOptions(args, ['--from', '--to'], ['--json']);
  if (files.length !== 1) throw new UsageError('report needs one file');
  const byProject = new Map();
  let total = 0;
  for (const e of readEntries(files[0])) {
    if ((from && e.day < from) || (to && e.day > to)) continue;
    const p = byProject.get(e.project) || { project: e.project, minutes: 0, entries: 0 };
    byProject.set(e.project, p);
    p.minutes += e.minutes;
    p.entries++;
    total += e.minutes;
  }
  const list = [...byProject.values()].sort((a, b) => b.minutes - a.minutes || (a.project < b.project ? -1 : 1));
  if (json) return JSON.stringify(list, null, 2) + '\n';
  return list.map((p) => line(p.project, p.minutes)).join('') + line('total', total);
}

module.exports = { run };
