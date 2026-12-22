'use strict';

const { BadRequest } = require('./errors');
const { exportCsv } = require('./export');
const { listParams } = require('./params');
const { page } = require('./products');

const json = (status, value) => ({ status, type: 'application/json', body: JSON.stringify(value) });

// handle answers a request for url, the part after the host.
async function handle(url) {
  const { pathname, searchParams } = new URL(url, 'http://shop');
  try {
    if (pathname === '/products') return json(200, await page(listParams(searchParams)));
    if (pathname === '/export.csv') return { status: 200, type: 'text/csv', body: await exportCsv() };
  } catch (err) {
    if (err instanceof BadRequest) return json(400, { error: err.message });
    throw err;
  }
  return json(404, { error: 'not found' });
}

module.exports = { handle };
