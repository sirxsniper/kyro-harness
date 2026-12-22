'use strict';

// checkDay returns day, which has to be one like 2026-05-04.
function checkDay(day) {
  if (!/^\d{4}-\d\d-\d\d$/.test(day) || Number.isNaN(Date.parse(day))) throw new Error(`${day} is not a day`);
  return day;
}

// span returns the minutes of a text like 09:00-10:05.
function span(text) {
  const m = /^(\d\d):(\d\d)-(\d\d):(\d\d)$/.exec(text);
  if (!m) throw new Error(`${text} is not a time from and to`);
  const [h1, m1, h2, m2] = m.slice(1).map(Number);
  return h2 * 60 + m2 - (h1 * 60 + m1);
}

module.exports = { checkDay, span };
