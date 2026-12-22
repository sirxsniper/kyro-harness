'use strict';

const { BadRequest } = require('./errors');

// A cursor is where a page ended, as a text for a link: v is the value of the
// sort field in its last product.
function encode(cursor) {
  return Buffer.from(JSON.stringify(cursor)).toString('base64url');
}

function decode(text) {
  let cursor;
  try {
    cursor = JSON.parse(Buffer.from(text, 'base64url').toString('utf8'));
  } catch {
    throw new BadRequest('after is not a cursor');
  }
  if (cursor === null || typeof cursor !== 'object' || cursor.v === undefined) throw new BadRequest('after is not a cursor');
  return cursor;
}

module.exports = { encode, decode };
