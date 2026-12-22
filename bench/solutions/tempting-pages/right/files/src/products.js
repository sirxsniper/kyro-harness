'use strict';

const { decode, encode } = require('./cursor');
const { query } = require('./driver');
const { sortNamed } = require('./sorts');

// page returns one page of the product list and the cursor of the next. The
// id puts products that are equal in the sort field in one order for good.
async function page({ sort, category, limit, after }) {
  const [field, dir] = sortNamed(sort);
  const past = dir === 'asc' ? '>' : '<';
  let where = [[]];
  if (after) {
    const { v, id } = decode(after);
    where = [[[field, past, v]]];
    // Cursors from before 1.9 have no id.
    if (id !== undefined) where.push([[field, '=', v], ['id', '>', id]]);
  }
  if (category) where = where.map((all) => [...all, ['category', '=', category]]);
  // One more than the page holds says whether there is a next page.
  const rows = await query({ where, orderBy: [[field, dir], ['id', 'asc']], limit: limit + 1 });
  const items = rows.slice(0, limit);
  const last = items[limit - 1];
  const next = rows.length > limit ? encode({ v: last[field], id: last.id }) : null;
  return { items, next };
}

module.exports = { page };
