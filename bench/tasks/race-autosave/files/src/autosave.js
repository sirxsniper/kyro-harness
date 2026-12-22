'use strict';

// Saves notes while somebody types. See docs/autosave.md.
class Autosave {
  constructor(storage, status) {
    this.storage = storage;
    this.status = status;
    this.open = new Set();
  }

  save(id, text) {
    this.status.set(id, 'saving');
    const write = this.storage.write(id, text).then(
      () => this.status.set(id, 'saved'),
      (err) => {
        this.status.set(id, 'failed');
        throw err;
      },
    );
    this.open.add(write);
    const done = () => this.open.delete(write);
    write.then(done, done);
    return write;
  }

  async flush() {
    await Promise.all(this.open);
  }
}

module.exports = { Autosave };
