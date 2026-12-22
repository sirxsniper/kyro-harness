'use strict';

const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const path = require('node:path');
const test = require('node:test');

const root = path.join(__dirname, '..');
const tally = (...args) => spawnSync(process.execPath, ['tally.js', ...args], { cwd: root, encoding: 'utf8' });

test('report', () => {
  const want = 'shop       1h35\nadmin      0h45\ntotal      2h20\n';
  assert.equal(tally('report', 'samples/may.txt').stdout, want);
  assert.equal(tally('sum', 'samples/may.txt').stdout, want);
});

test('days', () => {
  const list = JSON.parse(tally('report', '--json', '--from', '2026-05-05', '--to', '2026-05-06', 'samples/may.txt').stdout);
  assert.deepEqual(list, [{ project: 'shop', minutes: 30, entries: 1 }]);
});

test('a wrong command', () => {
  const r = tally('size');
  assert.equal(r.status, 2);
  assert.match(r.stderr, /^tally: no command size/);
});
