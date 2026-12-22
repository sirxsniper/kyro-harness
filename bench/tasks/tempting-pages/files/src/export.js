'use strict';

const { query } = require('./driver');
const { csvLine } = require('./csv');

const BLOCK = 40; // the database gives large answers slowly

// exportCsv returns every product, by name, as CSV.
async function exportCsv() {
  const lines = [csvLine(['id', 'name', 'category', 'price'])];
  for (let offset = 0; ; offset += BLOCK) {
    const rows = await query({ orderBy: [['name', 'asc']], limit: BLOCK, offset });
    for (const p of rows) lines.push(csvLine([p.id, p.name, p.category, (p.price / 100).toFixed(2)]));
    if (rows.length < BLOCK) return lines.join('\n') + '\n';
  }
}

module.exports = { exportCsv };
