'use strict';

const assert = require('node:assert/strict');
const test = require('node:test');
const { createApp } = require('../src/app');
const { MemoryStorage } = require('../src/storage/memory');

test('an edit is stored', async () => {
  const app = createApp({ storage: new MemoryStorage() });
  await app.edit('list', 'milk');
  assert.equal(await app.read('list'), 'milk');
  assert.equal(app.status('list'), 'saved');
});

test('the status goes from saving to saved', async () => {
  const seen = [];
  const app = createApp({ storage: new MemoryStorage(), onStatus: (id, s) => seen.push(`${id} ${s}`) });
  await app.edit('list', 'milk');
  assert.deepEqual(seen, ['list saving', 'list saved']);
});

test('a failed write rejects', async () => {
  const storage = new MemoryStorage();
  storage.write = async () => { throw new Error('disk full'); };
  const app = createApp({ storage });
  await assert.rejects(app.edit('list', 'milk'), /disk full/);
  assert.equal(app.status('list'), 'failed');
});

test('a note needs a name', async () => {
  const app = createApp({ storage: new MemoryStorage() });
  await assert.rejects(app.edit(' ', 'milk'), /needs a name/);
});
