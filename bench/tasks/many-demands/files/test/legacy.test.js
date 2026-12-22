'use strict';

const assert = require('node:assert/strict');
const test = require('node:test');
const { legacyMinutes } = require('../lib/legacy');

test('old invoices', () => {
  assert.equal(legacyMinutes('2023-01-02 09:00-10:05 shop\n\n2023-01-03 23:00-01:00 shop\n'), '65m');
});
