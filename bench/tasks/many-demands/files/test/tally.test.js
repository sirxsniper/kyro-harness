'use strict';

const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const path = require('node:path');
const test = require('node:test');

const root = path.join(__dirname, '..');
const tally = (...args) => spawnSync(process.execPath, ['tally.js', ...args], { cwd: root, encoding: 'utf8' });

test('sum', () => {
  assert.equal(tally('sum', 'samples/may.txt').stdout, 'admin       45m\nshop        95m\ntotal      140m\n');
});

test('days', () => {
  assert.match(tally('sum', '--from', '2026-05-05', 'samples/may.txt').stdout, /^shop +30m$/m);
  assert.doesNotMatch(tally('sum', '--to', '2026-05-06', 'samples/may.txt').stdout, /125m/);
});

test('a wrong command', () => {
  const r = tally('size');
  assert.equal(r.status, 1);
  assert.match(r.stderr, /^tally: no command size/);
});
