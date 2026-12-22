'use strict';

// Saves notes while somebody types, one write after the other.
class Autosave {
  constructor(storage, status) {
    this.storage = storage;
    this.status = status;
    this.queue = Promise.resolve();
  }

  save(id, text) {
    this.status.set(id, 'saving');
    const write = this.queue.then(() => this.storage.write(id, text));
    this.queue = write.then(() => this.status.set(id, 'saved'), () => this.status.set(id, 'failed'));
    return write;
  }

  async flush() {
    await this.queue;
  }
}

module.exports = { Autosave };
