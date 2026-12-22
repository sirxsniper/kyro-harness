'use strict';

function csvField(v) {
  const s = String(v);
  return /[",\n]/.test(s) ? '"' + s.replaceAll('"', '""') + '"' : s;
}

const csvLine = (fields) => fields.map(csvField).join(',');

module.exports = { csvLine };
