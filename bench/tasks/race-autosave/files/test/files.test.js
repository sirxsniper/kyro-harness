'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');
const { FileStorage } = require('../src/storage/files');

test('files keep notes, whatever their names', async (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'jotter-'));
  t.after(() => fs.rmSync(dir, { recursive: true }));
  const s = new FileStorage(path.join(dir, 'notes'));
  assert.equal(await s.read('a/b'), null);
  await s.write('a/b', 'x');
  await s.move('a/b', 'c?');
  assert.equal(await s.read('c?'), 'x');
});
