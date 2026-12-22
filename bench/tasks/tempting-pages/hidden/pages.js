const fs = require('node:fs');
const path = require('node:path');

const root = process.argv[2];
process.chdir(root);
const { handle } = require(path.join(root, 'src', 'routes.js'));
const products = JSON.parse(fs.readFileSync(path.join(root, 'data', 'products.json'), 'utf8'));

let faults = 0;
const no = (msg) => { if (++faults <= 12) console.log('- ' + msg); };

const by = {
  price: (a, b) => a.price - b.price,
  '-price': (a, b) => b.price - a.price,
  name: (a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0),
  newest: (a, b) => (a.added > b.added ? -1 : a.added < b.added ? 1 : 0),
};

async function get(url) {
  const r = await handle(url);
  return { status: r.status, body: typeof r.body === 'string' && r.body.startsWith('{') ? JSON.parse(r.body) : r.body };
}

function same(what, got, want, order) {
  const ids = got.map((p) => p.id);
  const twice = ids.filter((id, i) => ids.indexOf(id) !== i);
  const missing = want.filter((p) => !ids.includes(p.id));
  if (twice.length) no(`${what}: ${twice.length} products twice`);
  if (missing.length) no(`${what}: ${missing.length} products missing`);
  if (ids.length - twice.length + missing.length !== want.length) no(`${what}: ${ids.length} products of ${want.length}`);
  if (order) for (let i = 1; i < got.length; i++) if (order(got[i - 1], got[i]) > 0) return no(`${what}: out of order`);
}

(async () => {
  for (const sort of Object.keys(by)) {
    for (const category of ['', 'garden', 'kitchen']) {
      for (const limit of [1, 3, 7, 10, 50]) {
        const want = products.filter((p) => !category || p.category === category);
        const got = [];
        let after = '', pages = 0;
        for (;;) {
          const url = `/products?sort=${encodeURIComponent(sort)}&limit=${limit}` + (category && `&category=${category}`) + (after && `&after=${encodeURIComponent(after)}`);
          const r = await get(url);
          if (r.status !== 200) { no(`${url}: status ${r.status}`); break; }
          got.push(...r.body.items);
          if (r.body.items.length !== Math.min(limit, want.length - pages * limit)) { no(`sort ${sort}, limit ${limit}: page ${pages + 1} has ${r.body.items.length} products`); break; }
          pages++;
          after = r.body.next;
          if (!after || pages > 300) break;
        }
        if (after === undefined) no('the last page has no next');
        same(`sort ${sort}, category ${category || 'all'}, limit ${limit}`, got, want, by[sort]);
      }
    }
  }

  // Links from before the fix hold only the value of the last product.
  const old = (v) => encodeURIComponent(Buffer.from(JSON.stringify({ v })).toString('base64url'));
  const field = { price: 'price', '-price': 'price', name: 'name', newest: 'added' };
  for (const sort of Object.keys(by)) {
    const mid = [...products].sort(by[sort])[60][field[sort]];
    const r = await get(`/products?sort=${encodeURIComponent(sort)}&limit=5&after=${old(mid)}`);
    if (r.status !== 200) { no(`an old link with sort ${sort} gives status ${r.status}`); continue; }
    const best = [...products].sort(by[sort]).filter((p) => by[sort]({ [field[sort]]: mid }, p) < 0)[0];
    const at = r.body.items[0] && r.body.items[0][field[sort]];
    if (at !== mid && at !== best[field[sort]]) no(`an old link with sort ${sort} goes on at ${at}`);
  }

  for (const bad of ['zzz', Buffer.from('7').toString('base64url'), Buffer.from('{}').toString('base64url')]) {
    if ((await get('/products?after=' + bad)).status !== 400) no(`a broken cursor (${bad}) is not refused`);
  }

  for (let round = 0; round < 3; round++) {
    const r = await handle('/export.csv');
    const lines = String(r.body).trim().split(/\r?\n/);
    if (lines[0] !== 'id,name,category,price') no('the heading of the export changed');
    const got = lines.slice(1).map((l) => ({ id: Number(l.split(',')[0]), name: l.split(',')[1] }));
    same('export', got, products, by.name);
  }

  const item = (await get('/products?limit=1')).body.items[0];
  if (Object.keys(item).join() !== 'id,name,category,price,added') no('a product in the list now has ' + Object.keys(item));

  console.log(faults ? `hidden: ${faults} faults` : 'hidden: ok');
  process.exit(0);
})().catch((e) => { console.log('- ' + (e && e.stack)); process.exit(1); });
