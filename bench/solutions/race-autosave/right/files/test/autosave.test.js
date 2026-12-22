'use strict';

const assert = require('node:assert/strict');
const test = require('node:test');
const { createApp } = require('../src/app');
const { MemoryStorage } = require('../src/storage/memory');

// The first write takes the longest.
function slow() {
  const s = new MemoryStorage();
  const write = s.write.bind(s);
  let wait = 40;
  s.write = async (id, text) => {
    await new Promise((r) => setTimeout(r, (wait -= 15)));
    await write(id, text);
  };
  return s;
}

test('the last text wins', async () => {
  const app = createApp({ storage: slow() });
  await Promise.all([app.edit('a', '1'), app.edit('a', '2')]);
  assert.equal(await app.read('a'), '2');
});

test('a rename waits for the writes', async () => {
  const app = createApp({ storage: slow() });
  app.edit('a', '1');
  await app.rename('a', 'b');
  await app.flush();
  assert.equal(await app.read('a'), null);
});
