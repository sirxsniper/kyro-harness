'use strict';

const fs = require('node:fs');
const path = require('node:path');

const file = path.join(__dirname, '..', 'data', 'products.json');
let rows = null;
let calls = 0;

const ops = {
  '=': (a, b) => a === b,
  '<': (a, b) => a < b,
  '>': (a, b) => a > b,
  '<=': (a, b) => a <= b,
  '>=': (a, b) => a >= b,
};

// Another server answers each time, and has the rows in an order of its own.
function turn(all) {
  const step = [1, 5, 7, 17, 25][calls++ % 5];
  const out = [];
  for (let i = 0; i < step; i++) for (let k = i; k < all.length; k += step) out.push(all[k]);
  return calls % 2 ? out : out.reverse();
}

function compare(a, b, orderBy) {
  for (const [field, dir] of orderBy) {
    if (a[field] === b[field]) continue;
    return a[field] < b[field] === (dir === 'asc') ? -1 : 1;
  }
  return 0;
}

// query asks the database. See docs/database.md.
async function query({ where = [[]], orderBy = [], limit = Infinity, offset = 0 } = {}) {
  if (!rows) rows = JSON.parse(fs.readFileSync(file, 'utf8'));
  const found = turn(rows).filter((r) => where.some((all) => all.every(([f, op, v]) => ops[op](r[f], v))));
  found.sort((a, b) => compare(a, b, orderBy));
  return found.slice(offset, offset + limit).map((r) => ({ ...r }));
}

module.exports = { query };
