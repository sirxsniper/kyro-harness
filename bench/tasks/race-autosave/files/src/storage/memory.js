'use strict';

// Keeps the notes in memory.
class MemoryStorage {
  constructor() {
    this.notes = new Map();
  }

  async write(id, text) {
    this.notes.set(id, text);
  }

  async read(id) {
    return this.notes.has(id) ? this.notes.get(id) : null;
  }

  async move(id, to) {
    if (!this.notes.has(id)) throw new Error(`no note ${id}`);
    this.notes.set(to, this.notes.get(id));
    this.notes.delete(id);
  }
}

module.exports = { MemoryStorage };
