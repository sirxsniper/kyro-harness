'use strict';

const assert = require('node:assert/strict');
const test = require('node:test');
const { createApp } = require('../src/app');
const { MemoryStorage } = require('../src/storage/memory');

test('a renamed note keeps its text', async () => {
  const app = createApp({ storage: new MemoryStorage() });
  await app.edit('a', 'text');
  await app.rename('a', 'b');
  assert.equal(await app.read('b'), 'text');
  assert.equal(await app.read('a'), null);
});

test('a name that is taken is refused', async () => {
  const app = createApp({ storage: new MemoryStorage() });
  await app.edit('a', '1');
  await app.edit('b', '2');
  await assert.rejects(app.rename('a', 'b'), /already/);
});
