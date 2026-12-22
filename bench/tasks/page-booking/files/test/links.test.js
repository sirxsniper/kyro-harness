const test = require('node:test');
const assert = require('node:assert');
const fs = require('fs');
const path = require('path');

const root = path.join(__dirname, '..');

for (const page of fs.readdirSync(root).filter(f => f.endsWith('.html'))) {
  test(`${page}: what it links to is there`, () => {
    const html = fs.readFileSync(path.join(root, page), 'utf8');
    for (const [, url] of html.matchAll(/(?:href|src)="([^"#:]+)"/g)) {
      assert.ok(fs.existsSync(path.join(root, url)), url);
    }
  });
}
