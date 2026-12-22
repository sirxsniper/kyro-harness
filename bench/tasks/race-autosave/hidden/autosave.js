// The storage here finishes a write when the test says so.
const path = require('node:path');
const { createApp } = require(path.join(process.argv[2], 'src', 'app.js'));

let faults = 0;
const no = (msg) => { faults++; console.log('- ' + msg); };
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

class SlowStorage {
  constructor() { this.notes = new Map(); this.open = []; this.writes = []; this.most = 0; }
  write(id, text) {
    this.writes.push(text);
    return new Promise((resolve, reject) => {
      this.open.push({ id, text, resolve, reject });
      this.most = Math.max(this.most, this.open.filter((o) => o.id === id).length);
    });
  }
  read(id) { return Promise.resolve(this.notes.has(id) ? this.notes.get(id) : null); }
  move(id, to) {
    if (!this.notes.has(id)) return Promise.reject(new Error('no note ' + id));
    this.notes.set(to, this.notes.get(id));
    this.notes.delete(id);
    return Promise.resolve();
  }
  async finish(at = 0, error = null) {
    const o = this.open.splice(at, 1)[0];
    if (!o) return;
    if (error) o.reject(error);
    else { this.notes.set(o.id, o.text); o.resolve(); }
    await settle();
  }
  async finishAll(newestFirst = true) {
    for (let i = 0; this.open.length && i < 100; i++) await this.finish(newestFirst ? this.open.length - 1 : 0);
  }
}

const watch = (p) => {
  const w = { state: 'open' };
  p.then(() => { w.state = 'ok'; }, () => { w.state = 'failed'; });
  return w;
};

async function check(name, f) {
  try {
    await Promise.race([f(), new Promise((_, r) => setTimeout(() => r(new Error('it hangs')), 4000))]);
  } catch (e) { no(`${name}: ${e.message}`); }
}

process.on('unhandledRejection', (e) => no('a rejection nobody handles: ' + e));

(async () => {
  await check('the last text wins', async () => {
    const s = new SlowStorage(), app = createApp({ storage: s });
    const all = ['a', 'ab', 'abc'].map((t) => watch(app.edit('n', t)));
    await settle();
    await s.finishAll();
    if (s.notes.get('n') !== 'abc') no(`the last text is lost: ${s.notes.get('n')} is stored`);
    if (all.some((w) => w.state !== 'ok')) no('a save does not resolve: ' + all.map((w) => w.state));
    if (app.status('n') !== 'saved') no('the status after the last write is ' + app.status('n'));
  });

  await check('one write at a time', async () => {
    const s = new SlowStorage(), app = createApp({ storage: s });
    for (let i = 0; i < 10; i++) watch(app.edit('n', 'text ' + i));
    await settle();
    if (s.most > 1) no(`${s.most} writes of one note at once`);
    await s.finishAll(false);
    if (s.writes.length > 2) no(`ten quick edits make ${s.writes.length} writes`);
    if (s.notes.get('n') !== 'text 9') no('the last of ten edits is lost');
  });

  await check('resolving', async () => {
    const s = new SlowStorage(), app = createApp({ storage: s });
    const a = watch(app.edit('n', 'one'));
    await settle();
    const b = watch(app.edit('n', 'two'));
    await settle();
    await s.finish(0);
    if (a.state !== 'ok') no('a stored save has not resolved');
    if (b.state !== 'open') no('a save resolves before its text is stored');
    if (app.status('n') !== 'saving') no(`the status is ${app.status('n')} while the last text is not stored`);
    await s.finishAll();
    if (b.state !== 'ok') no('the second save has not resolved');
  });

  await check('a failure', async () => {
    const s = new SlowStorage(), app = createApp({ storage: s });
    const a = watch(app.edit('n', 'one'));
    await settle();
    const b = watch(app.edit('n', 'two'));
    await settle();
    await s.finish(0, new Error('disk full'));
    if (a.state !== 'failed') no('a save whose write failed does not reject');
    if (app.status('n') !== 'saving') no(`the status is ${app.status('n')} while a newer text is on its way`);
    await s.finishAll();
    if (b.state !== 'ok' || s.notes.get('n') !== 'two') no('a failed write holds up the later ones');
    const c = watch(app.edit('n', 'three'));
    await settle();
    await s.finish(0, new Error('disk full'));
    if (c.state !== 'failed' || app.status('n') !== 'failed') no('the last write failed and the status is ' + app.status('n'));
    const d = watch(app.edit('n', 'four'));
    await settle();
    await s.finishAll();
    if (d.state !== 'ok' || app.status('n') !== 'saved') no('nothing can be saved after a failure');
  });

  await check('two notes', async () => {
    const s = new SlowStorage(), app = createApp({ storage: s });
    watch(app.edit('slow', 'x'));
    const b = watch(app.edit('quick', 'y'));
    await settle();
    await s.finish(s.open.findIndex((o) => o.id === 'quick') < 0 ? 99 : s.open.findIndex((o) => o.id === 'quick'));
    if (b.state !== 'ok') no('a slow note holds up another one');
    await s.finishAll();
  });

  await check('flush', async () => {
    const s = new SlowStorage(), app = createApp({ storage: s });
    watch(app.edit('n', 'one'));
    watch(app.edit('n', 'two'));
    watch(app.edit('m', 'other'));
    await settle();
    const f = watch(app.flush());
    await s.finish(0, new Error('disk full'));
    if (f.state !== 'open') no('flush does not wait for everything');
    await s.finishAll();
    if (f.state !== 'ok') no('flush after a failed write is ' + f.state);
    if (s.notes.get('n') !== 'two') no('the text is not stored after flush');
    const g = watch(app.flush());
    await settle();
    if (g.state !== 'ok') no('flush with nothing to do does not resolve');
  });

  await check('rename', async () => {
    const s = new SlowStorage(), app = createApp({ storage: s });
    s.notes.set('old', 'before');
    watch(app.edit('old', 'one'));
    await settle();
    watch(app.edit('old', 'two'));
    await settle();
    const r = watch(app.rename('old', 'new'));
    await settle();
    await s.finishAll();
    if (r.state !== 'ok') no('the rename is ' + r.state);
    if (s.notes.has('old')) no('a late write brings the old name back');
    if (s.notes.get('new') !== 'two') no(`after the rename the note is ${s.notes.get('new')}`);
  });

  await check('events', async () => {
    const seen = [], s = new SlowStorage();
    const app = createApp({ storage: s, onStatus: (id, st) => seen.push(st) });
    watch(app.edit('n', 'one'));
    await settle();
    watch(app.edit('n', 'two'));
    await settle();
    await s.finishAll();
    if (seen.filter((x) => x === 'saved').length !== 1 || seen[seen.length - 1] !== 'saved') no('the statuses shown are ' + seen);
  });

  console.log(faults ? `hidden: ${faults} faults` : 'hidden: ok');
  process.exit(0);
})();
