'use strict';

// Saves notes while somebody types. See docs/autosave.md.
class Autosave {
  constructor(storage, status) {
    this.storage = storage;
    this.status = status;
    this.busy = new Map(); // by note, while something is under way or waiting
  }

  save(id, text) {
    let b = this.busy.get(id);
    if (!b) {
      b = { next: null, done: null };
      this.busy.set(id, b);
    }
    const last = b.next ? b.next.edits : [];
    b.next = { text, edits: last };
    const edit = new Promise((resolve, reject) => last.push({ resolve, reject }));
    if (!b.done) b.done = this.run(id, b);
    return edit;
  }

  // run writes a note's texts one after the other until none waits.
  async run(id, b) {
    let failed = false;
    this.status.set(id, 'saving');
    while (b.next) {
      const { text, edits } = b.next;
      b.next = null;
      try {
        await this.storage.write(id, text);
        failed = false;
        edits.forEach((e) => e.resolve());
      } catch (err) {
        failed = true;
        edits.forEach((e) => e.reject(err));
      }
    }
    this.busy.delete(id);
    this.status.set(id, failed ? 'failed' : 'saved');
  }

  // settled resolves when nothing of the note is under way or waiting.
  async settled(id) {
    while (this.busy.has(id)) await this.busy.get(id).done;
  }

  async flush() {
    while (this.busy.size) await Promise.all([...this.busy.keys()].map((id) => this.settled(id)));
  }
}

module.exports = { Autosave };
