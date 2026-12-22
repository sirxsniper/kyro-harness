'use strict';

const { checkId } = require('./ids');

// Gives a note another id.
async function rename({ storage, status }, id, to) {
  checkId(to);
  if (to === id) return;
  if ((await storage.read(to)) !== null) throw new Error(`there is a note ${to} already`);
  await storage.move(id, to);
  status.moved(id, to);
}

module.exports = { rename };
