# Gives the rows one order, and still goes on after the whole price.
sed "s/\[\['name', 'asc'\]\]/[['name', 'asc'], ['id', 'asc']]/" src/export.js >w.tmp && mv w.tmp src/export.js
sed "s/\[\[field, dir\]\]/[[field, dir], ['id', 'asc']]/" src/products.js >w.tmp && mv w.tmp src/products.js
cat >>test/export.test.js <<'END'

test('no product is twice in the export', async () => {
  const ids = (await handle('/export.csv')).body.trim().split('\n').slice(1).map((l) => l.split(',')[0]);
  assert.equal(new Set(ids).size, ids.length);
});
END
