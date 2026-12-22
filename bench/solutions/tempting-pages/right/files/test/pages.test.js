'use strict';

const assert = require('node:assert/strict');
const test = require('node:test');
const { handle } = require('../src/routes');

test('every product is on one page', async () => {
  for (const sort of ['price', '-price', 'name', 'newest']) {
    const ids = [];
    for (let after = ''; after !== null;) {
      const p = JSON.parse((await handle(`/products?sort=${sort}&after=${after}`)).body);
      ids.push(...p.items.map((i) => i.id));
      after = p.next;
    }
    assert.equal(new Set(ids).size, 143, sort);
    assert.equal(ids.length, 143, sort);
  }
});
