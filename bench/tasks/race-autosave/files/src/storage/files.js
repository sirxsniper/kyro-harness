'use strict';

const fs = require('node:fs/promises');
const path = require('node:path');

// Keeps each note in a file of its own.
class FileStorage {
  constructor(dir) {
    this.dir = dir;
  }

  file(id) {
    return path.join(this.dir, encodeURIComponent(id) + '.txt');
  }

  async write(id, text) {
    await fs.mkdir(this.dir, { recursive: true });
    await fs.writeFile(this.file(id), text);
  }

  async read(id) {
    try {
      return await fs.readFile(this.file(id), 'utf8');
    } catch (err) {
      if (err.code === 'ENOENT') return null;
      throw err;
    }
  }

  async move(id, to) {
    await fs.rename(this.file(id), this.file(to));
  }
}

module.exports = { FileStorage };
