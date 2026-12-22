'use strict';

// Keeps the status of each note: saving, saved or failed.
class Status {
  constructor(onStatus) {
    this.onStatus = onStatus;
    this.byNote = new Map();
  }

  set(id, status) {
    this.byNote.set(id, status);
    this.onStatus(id, status);
  }

  of(id) {
    return this.byNote.get(id) || 'saved';
  }

  moved(id, to) {
    if (!this.byNote.has(id)) return;
    this.byNote.set(to, this.byNote.get(id));
    this.byNote.delete(id);
  }
}

module.exports = { Status };
