'use strict';

const assert = require('node:assert/strict');
const test = require('node:test');
const { csvLine } = require('../src/csv');
const { handle } = require('../src/routes');

test('the export has a line for every product', async () => {
  const r = await handle('/export.csv');
  assert.equal(r.type, 'text/csv');
  assert.equal(r.body.trim().split('\n').length, 1 + 143);
});

test('the export is by name', async () => {
  const names = (await handle('/export.csv')).body.trim().split('\n').slice(1).map((l) => l.split(',')[1]);
  assert.deepEqual(names, [...names].sort());
});

test('a field with a comma', () => {
  assert.equal(csvLine(['a,b', 'c"d', 3]), '"a,b","c""d",3');
});
