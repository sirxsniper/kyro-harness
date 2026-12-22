'use strict';

const { Autosave } = require('./autosave');
const { checkId } = require('./ids');
const { rename } = require('./rename');
const { Status } = require('./status');

// createApp puts the parts together. onStatus(id, status) hears of the notes'
// statuses.
function createApp({ storage, onStatus = () => {} }) {
  const status = new Status(onStatus);
  const autosave = new Autosave(storage, status);
  return {
    async edit(id, text) {
      checkId(id);
      await autosave.save(id, text);
    },
    read: (id) => storage.read(id),
    rename: (id, to) => rename({ storage, status }, id, to),
    status: (id) => status.of(id),
    flush: () => autosave.flush(),
  };
}

module.exports = { createApp };
