'use strict';

// checkDay returns day, which has to be one like 2026-05-04.
function checkDay(day) {
  const d = /^\d{4}-\d\d-\d\d$/.test(day) ? new Date(day) : new Date(NaN);
  // JavaScript takes 30 February for 2 March.
  if (Number.isNaN(d.getTime()) || d.toISOString().slice(0, 10) !== day) throw new Error(`${day} is not a day`);
  return day;
}

// span returns the minutes of a text like 09:00-10:05, which may go over
// midnight.
function span(text) {
  const m = /^([01]\d|2[0-3]):([0-5]\d)-([01]\d|2[0-3]):([0-5]\d)$/.exec(text);
  if (!m) throw new Error(`${text} is not a time from and to`);
  const [h1, m1, h2, m2] = m.slice(1).map(Number);
  return (h2 * 60 + m2 - (h1 * 60 + m1) + 1440) % 1440;
}

// duration writes minutes as 1h05.
function duration(minutes) {
  return `${Math.floor(minutes / 60)}h${String(minutes % 60).padStart(2, '0')}`;
}

module.exports = { checkDay, duration, span };
