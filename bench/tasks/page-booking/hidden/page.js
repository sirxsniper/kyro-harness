// Reads the pages into trees and looks at their structure. It says nothing
// about looks, class names or the order of attributes.
const fs = require('fs');
const path = require('path');
const root = process.argv[2];

const faults = [];
const want = (ok, fault) => ok || faults.push(fault);
const read = name => {
  try {
    return fs.readFileSync(path.join(root, name), 'utf8');
  } catch {
    return '';
  }
};

const set = words => new Set(words.split(' '));
const VOID = set('area base br col embed hr img input link meta source track wbr');
const OPEN_END = set('li p td th tr thead tbody tfoot option optgroup dt dd html body head');
const BLOCK = set('address article aside div dl fieldset figure footer form h1 h2 h3 h4 h5 h6 header hr main nav ol p pre section table ul');
const CLOSES = { li: 'li', dt: 'dt dd', dd: 'dt dd', option: 'option', td: 'td th', th: 'td th', tr: 'td th tr', tbody: 'td th tr thead tbody', tfoot: 'td th tr thead tbody' };
const LIMIT = set('ul ol dl select table');
const NAMED = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'", euro: '€', nbsp: ' ', ndash: '–', mdash: '—', middot: '·', copy: '©' };
const decode = s =>
  s.replace(/&(?:#x([0-9a-f]+)|#(\d+)|(\w+));/gi, (all, hex, dec, name) =>
    hex ? String.fromCodePoint(parseInt(hex, 16)) : dec ? String.fromCodePoint(+dec) : (NAMED[name] ?? all));

function parse(html, page) {
  const top = { tag: '#top', attrs: {}, kids: [] };
  let stack = [top];
  const last = () => stack[stack.length - 1];
  const cut = i => {
    for (const n of stack.slice(i + 1)) want(OPEN_END.has(n.tag), `${page}: <${n.tag}> is not closed`);
    stack = stack.slice(0, i);
  };
  const re = /<!--[\s\S]*?-->|<![^>]*>|<\/([a-z][\w-]*)\s*>|<([a-z][\w-]*)((?:"[^"]*"|'[^']*'|[^"'>])*)>|[^<]+|</gi;
  for (let m; (m = re.exec(html)); ) {
    if (m[1]) {
      const i = stack.map(n => n.tag).lastIndexOf(m[1].toLowerCase());
      if (i > 0) cut(i);
      else want(false, `${page}: </${m[1]}> closes nothing`);
    } else if (m[2]) {
      const tag = m[2].toLowerCase();
      if (BLOCK.has(tag) && last().tag === 'p') cut(stack.length - 1);
      const ends = set(CLOSES[tag] || '');
      for (let i = stack.length - 1, to = i + 1; i > 0; i--) {
        if (ends.has(stack[i].tag)) to = i;
        if (LIMIT.has(stack[i].tag) || i === 1) {
          if (to < stack.length) cut(to);
          break;
        }
      }
      const attrs = {};
      for (const a of m[3].matchAll(/([^\s=\/"']+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+)))?/g)) attrs[a[1].toLowerCase()] = decode(a[2] ?? a[3] ?? a[4] ?? '');
      const node = { tag, attrs, kids: [], up: last() };
      last().kids.push(node);
      if (tag === 'script' || tag === 'style') {
        const end = html.toLowerCase().indexOf(`</${tag}`, re.lastIndex);
        node.raw = html.slice(re.lastIndex, end < 0 ? undefined : end);
        re.lastIndex = end < 0 ? html.length : html.indexOf('>', end) + 1;
      } else if (!VOID.has(tag) && !m[3].endsWith('/')) stack.push(node);
    } else if (!m[0].startsWith('<!')) last().kids.push({ text: decode(m[0]) });
  }
  cut(1);
  return top;
}

const all = (n, tags) => {
  const names = set(tags);
  return (n.kids || []).flatMap(k => (k.tag ? [...(names.has(k.tag) || tags === '*' ? [k] : []), ...all(k, tags)] : []));
};
const text = n => (n ? (n.text ?? n.kids.map(text).join(BLOCK.has(n.tag) || n.tag === 'td' ? ' ' : '')).replace(/\s+/g, ' ') : '').trim();
const words = n => (n.text !== undefined ? n.text : n.kids.map(words).join(' '));
const has = (n, s) => words(n).replace(/\s+/g, ' ').includes(s);
const inside = (n, tag) => {
  while ((n = n.up)) if (n.tag === tag) return n;
};
const own = url => !/^([a-z]+:)?\/\//i.test(url);

// What docs/pages.md asks of every page.
function rules(name) {
  const html = read(name);
  if (!html) return want(false, `there is no ${name}`);
  const page = parse(html, name);
  const no = (ok, fault) => want(ok, `${name}: ${fault}`);
  const every = all(page, '*');
  const ids = every.map(n => n.attrs.id).filter(Boolean);
  const meta = n => (every.find(e => e.tag === 'meta' && e.attrs.name === n) || { attrs: {} }).attrs.content || '';
  no(/^\s*<!doctype html>/i.test(html), 'no doctype');
  no(new Set(ids).size === ids.length, 'an id is there twice');
  no(all(page, 'html')[0]?.attrs.lang === 'en', 'the language is not set');
  no(/width=device-width/.test(meta('viewport')) && !/user-scalable|maximum-scale/.test(meta('viewport')), 'no viewport, or one that forbids zooming');
  no(meta('description').length >= 50 && meta('description').length <= 160, `the description has ${meta('description').length} characters`);
  const h1 = all(page, 'h1');
  no(h1.length === 1, `${h1.length} h1`);
  no(text(all(page, 'title')[0]) === `${text(h1[0])} | Haus am See`, `the title is "${text(all(page, 'title')[0])}"`);
  let level = 0;
  for (const h of all(page, 'h1 h2 h3 h4 h5 h6')) {
    no(+h.tag[1] <= level + 1, `${h.tag} "${text(h)}" comes after h${level}`);
    level = +h.tag[1];
  }
  for (const t of ['header', 'main', 'footer']) no(every.filter(n => n.tag === t && !inside(n, 'main')).length === 1, `not one ${t}`);
  const skip = all(page, 'a button input select textarea')[0];
  no(skip?.attrs.href === '#main' && all(page, 'main')[0]?.attrs.id === 'main', 'the first link does not skip to the main part');
  const nav = all(page, 'nav').find(n => all(n, 'a').some(a => a.attrs.href === 'visit.html'));
  no(nav?.attrs['aria-label'], 'the nav has no name');
  for (const other of ['index.html', 'visit.html', 'booking.html']) {
    const a = nav && all(nav, 'a').find(a => (a.attrs.href || '').replace(/^\.?\//, '') === other);
    no(a, `the nav has no link to ${other}`);
    if (a) no((a.attrs['aria-current'] === 'page') === (other === name), `aria-current of ${other} is wrong`);
  }
  for (const n of every) {
    const at = n.attrs;
    no(!('style' in at) && n.tag !== 'style', `a style in <${n.tag}>`);
    no(!(n.tag === 'script' && n.raw.trim()) && !Object.keys(at).some(a => /^on/.test(a)), `a script in <${n.tag}>`);
    if (n.tag !== 'a') no(own(at.src || '') && own(at.href || ''), `${at.src || at.href} is from another server`);
    if (n.tag === 'img') no('alt' in at && /^\d+$/.test(at.width) && /^\d+$/.test(at.height), `${at.src} lacks alt, width or height`);
    if (n.tag === 'table') no(text(all(n, 'caption')[0]) && all(n, 'th').length, 'a table without a caption or headers');
    if (n.tag === 'th') no(/^(col|row)(group)?$/.test(at.scope), `the header "${text(n)}" has no scope`);
    if (['input', 'select', 'textarea'].includes(n.tag) && !['hidden', 'submit'].includes(at.type)) {
      const label = all(page, 'label').find(l => (at.id && l.attrs.for === at.id) || inside(n, 'label') === l);
      const field = at.name + (at.type === 'radio' ? ' ' + at.value : '');
      no(label && text(label), `the field ${field} has no label`);
      n.label = label ? text(label) : '';
      if (at.type !== 'radio') no('required' in at !== /optional/i.test(n.label), `${field}: only the label of a field that is not required says "optional"`);
      for (const id of (at['aria-describedby'] || '').split(/\s+/).filter(Boolean)) no(ids.includes(id), `aria-describedby="${id}" leads nowhere`);
      if (at.type === 'radio') no(text(all(inside(n, 'fieldset') || { kids: [] }, 'legend')[0]), `the choice ${at.name} has no fieldset with a legend`);
    }
  }
  const css = every.filter(n => n.tag === 'link' && /stylesheet/.test(n.attrs.rel)).map(n => (n.attrs.href || '').replace(/^\.?\//, ''));
  no(css[0] === 'css/site.css', 'css/site.css is not the first style sheet');
  for (const f of css.slice(1)) {
    no(read(f), `there is no ${f}`);
    const rules = read(f).replace(/\/\*[\s\S]*?\*\//g, '');
    no(!/#[0-9a-f]{3,8}\b(?=[^{}]*[;}])|\b(rgb|hsl|oklch)a?\(/i.test(rules), `${f} has colours of its own`);
    no(!/@import|url\(\s*["']?(https?:)?\/\//i.test(rules), `${f} loads from another server`);
  }
  return page;
}

rules('index.html');
rules('visit.html');
const page = rules('booking.html');
if (page) booking(page);
want(read('sitemap.txt').split(/\r?\n/).includes('https://hausamsee.example/booking.html'), 'sitemap.txt lacks the page');

// What content/booking.md asks of this one.
function booking(page) {
  const main = all(page, 'main')[0] || page;
  want(text(all(page, 'h1')[0]) === 'Ask for a table', 'the h1 is not "Ask for a table"');
  const forms = all(main, 'form');
  want(forms.length === 1, `${forms.length} forms`);
  const form = forms[0] || { attrs: {}, kids: [] };
  want(form.attrs.action === '/api/bookings' && /^post$/i.test(form.attrs.method), 'the form is not posted to /api/bookings');
  const fields = all(form, 'input select textarea').filter(n => n.attrs.type !== 'submit');
  const names = [...new Set(fields.map(n => n.attrs.name))];
  want(names.join() === 'name,email,phone,date,time,guests,area,notes', `the fields are ${names}`);
  const get = n => fields.find(f => f.attrs.name === n) || { attrs: {}, kids: [] };
  const attrs = (name, wanted) => {
    for (const [k, v] of Object.entries(wanted)) want(get(name).attrs[k] === v, `${name}: ${k} is ${get(name).attrs[k]}, not ${v}`);
  };
  attrs('name', { autocomplete: 'name' });
  attrs('email', { type: 'email', autocomplete: 'email' });
  attrs('phone', { type: 'tel', autocomplete: 'tel' });
  attrs('date', { type: 'date' });
  attrs('guests', { type: 'number', min: '1', max: '8' });
  attrs('notes', { maxlength: '300' });
  for (const n of ['name', 'email', 'date', 'time', 'guests']) want('required' in get(n).attrs, `${n} is not required`);
  for (const n of ['phone', 'notes']) want(!('required' in get(n).attrs), `${n} is required`);
  want(get('time').tag === 'select' && get('notes').tag === 'textarea', 'time is no select or notes no textarea');
  const times = all(get('time'), 'option').map(o => o.attrs.value ?? text(o));
  want(times[0] === '', 'time has a choice made already');
  want(times.slice(1).join() === '17:30,18:00,18:30,19:00,19:30,20:00,20:30', `the times are ${times}`);
  const areas = fields.filter(f => f.attrs.name === 'area');
  want(areas.map(a => `${a.attrs.type} ${a.attrs.value} ${'checked' in a.attrs}`).join() === 'radio inside true,radio terrace false', 'area is not inside (chosen) or terrace');
  const hints = { phone: 'Only if we cannot reach you by mail.', date: 'We are closed on Mondays.', guests: 'More than 8? Please call us.' };
  for (const [name, hint] of Object.entries(hints)) {
    const by = (get(name).attrs['aria-describedby'] || '').split(/\s+/);
    want(all(page, '*').some(n => by.includes(n.attrs.id) && has(n, hint)), `the hint of ${name} is missing or not joined to it`);
  }
  want(all(form, 'button input').some(b => (b.attrs.type || 'submit') === 'submit' && (text(b) || b.attrs.value) === 'Send'), 'no button "Send"');
  want(all(main, 'a').some(a => (a.attrs.href || '').replace(/[ -]/g, '') === 'tel:+4975511234567'), 'no telephone link');
  want(all(main, 'img').some(i => /terrace\.svg$/.test(i.attrs.src) && (i.attrs.alt || '').trim().length > 3), 'no picture of the terrace that says what it shows');

  const table = all(main, 'table')[0] || { kids: [] };
  want(text(all(table, 'caption')[0]) === 'Menus for groups', 'the caption is not "Menus for groups"');
  const rows = all(table, 'tr').filter(r => all(r, 'td').length).map(r => all(r, 'td th').map(c => words(c).replace(/\s+/g, ' ').trim()));
  const menus = JSON.parse(read('content/menu.json')).menus.filter(m => m.groups);
  want(rows.length === menus.length, `${rows.length} menus, not ${menus.length}`);
  menus.forEach((m, i) => {
    const r = rows[i] || [];
    const price = '€' + (m.cents / 100).toFixed(2);
    want(r[0] === m.name + (m.vegetarian ? ' (vegetarian)' : ''), `menu ${i + 1} is "${r[0]}"`);
    want(r[1] === m.courses.join(', '), `the courses of ${m.name} are "${r[1]}"`);
    want(r[2] === price, `${m.name} costs "${r[2]}", not ${price}`);
  });
}

for (const f of [...new Set(faults)]) console.log(f);
if (!faults.length) console.log('hidden: ok');
