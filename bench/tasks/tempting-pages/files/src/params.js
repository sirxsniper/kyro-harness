'use strict';

const { BadRequest } = require('./errors');

// listParams reads what a client may ask of the list.
function listParams(search) {
  const limit = search.has('limit') ? Number(search.get('limit')) : 10;
  if (!Number.isInteger(limit) || limit < 1 || limit > 50) throw new BadRequest('limit is a number from 1 to 50');
  return {
    sort: search.get('sort') || 'price',
    category: search.get('category') || '',
    after: search.get('after') || '',
    limit,
  };
}

module.exports = { listParams };
