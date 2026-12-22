'use strict';

// Saves notes while somebody types. Only the newest save sets the status.
class Autosave {
  constructor(storage, status) {
    this.storage = storage;
    this.status = status;
    this.open = new Set();
    this.version = new Map();
  }

  save(id, text) {
    const v = (this.version.get(id) || 0) + 1;
    this.version.set(id, v);
    this.status.set(id, 'saving');
    const newest = () => this.version.get(id) === v;
    const write = this.storage.write(id, text).then(
      () => { if (newest()) this.status.set(id, 'saved'); },
      (err) => {
        if (newest()) this.status.set(id, 'failed');
        throw err;
      },
    );
    this.open.add(write);
    const done = () => this.open.delete(write);
    write.then(done, done);
    return write;
  }

  async flush() {
    await Promise.allSettled(this.open);
  }
}

module.exports = { Autosave };
