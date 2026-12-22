'use strict';

const { BadRequest } = require('./errors');

// The sort orders of the list: the field and the direction of each.
const sorts = {
  price: ['price', 'asc'],
  '-price': ['price', 'desc'],
  name: ['name', 'asc'],
  newest: ['added', 'desc'],
};

function sortNamed(name) {
  if (!Object.hasOwn(sorts, name)) throw new BadRequest(`no sort order ${name}`);
  return sorts[name];
}

module.exports = { sortNamed };
