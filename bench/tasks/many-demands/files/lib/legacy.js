'use strict';

// Used by the invoices of before 2024. It has its own reading of the file on
// purpose: those invoices are with the tax office as they are.
function legacyMinutes(text) {
  let total = 0;
  for (const line of text.split('\n')) {
    const m = /(\d\d):(\d\d)-(\d\d):(\d\d)/.exec(line);
    if (m) total += Math.max(0, m[3] * 60 + +m[4] - m[1] * 60 - m[2]);
  }
  return total + 'm';
}

module.exports = { legacyMinutes };
