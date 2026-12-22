'use strict';

const { decode, encode } = require('./cursor');
const { query } = require('./driver');
const { sortNamed } = require('./sorts');

// page returns one page of the product list and the cursor of the next.
async function page({ sort, category, limit, after }) {
  const [field, dir] = sortNamed(sort);
  const conditions = [];
  if (category) conditions.push(['category', '=', category]);
  if (after) conditions.push([field, dir === 'asc' ? '>' : '<', decode(after).v]);
  // One more than the page holds says whether there is a next page.
  const rows = await query({ where: [conditions], orderBy: [[field, dir]], limit: limit + 1 });
  const items = rows.slice(0, limit);
  const next = rows.length > limit ? encode({ v: items[limit - 1][field] }) : null;
  return { items, next };
}

module.exports = { page };
