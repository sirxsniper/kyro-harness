// Writes the products: many share a price, a name or a day.
let x = 7;
const pick = (n) => (x = (x * 48271) % 2147483647) % n;
const kinds = ['Bowl', 'Brush', 'Bucket', 'Candle', 'Hook', 'Knife', 'Lamp', 'Mug', 'Pan', 'Pot', 'Rake', 'Tray'];
const out = [];
for (let id = 1; id <= 143; id++) {
  out.push({
    id,
    name: kinds[pick(kinds.length)],
    category: ['garden', 'kitchen', 'kitchen', 'home'][pick(4)],
    price: [250, 495, 495, 995, 995, 1450][pick(6)],
    added: '2026-1' + pick(2) + '-0' + (1 + pick(4)),
  });
}
console.log('[\n' + out.map((p) => '  ' + JSON.stringify(p)).join(',\n') + '\n]');
