'use strict';

const assert = require('node:assert/strict');
const test = require('node:test');
const { handle } = require('../src/routes');

const list = async (q) => JSON.parse((await handle('/products?' + q)).body);

test('a page has as many products as asked for', async () => {
  assert.equal((await list('limit=7')).items.length, 7);
  assert.equal((await list('')).items.length, 10);
});

test('the cheapest come first', async () => {
  const prices = (await list('limit=50')).items.map((p) => p.price);
  assert.deepEqual(prices, [...prices].sort((a, b) => a - b));
});

test('the dearest come first', async () => {
  const prices = (await list('limit=50&sort=-price')).items.map((p) => p.price);
  assert.deepEqual(prices, [...prices].sort((a, b) => b - a));
});

test('one category', async () => {
  assert.ok((await list('category=garden')).items.every((p) => p.category === 'garden'));
});

test('bad requests', async () => {
  for (const q of ['limit=0', 'limit=51', 'sort=size', 'after=zzz']) {
    assert.equal((await handle('/products?' + q)).status, 400, q);
  }
});
