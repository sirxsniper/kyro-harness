package tools

// pageScript is what the browser tool runs in a page, in a script world of
// its own that the page's scripts cannot reach. It is one expression: a
// function given the number refs start after, which gives the object whose
// functions the tool calls. Refs stay with their element for as long as
// the document lives.
const pageScript = `(base) => {
const K = {n: base, els: new Map(), ids: new WeakMap(), old: []};
const MAXNODES = 30000, MAXLINES = 4000;
const clean = s => String(s == null ? '' : s).replace(/[\s\u0000-\u001f\u007f-\u009f\u200b-\u200f\u2028-\u202e\u2060-\u206f\ufeff]+/g, ' ').trim();
// plain is page text that cannot pass for a ref of ours.
const plain = s => clean(s).replace(/\[(?=e\d)/g, '(');
const cut = (s, n) => { const c = Array.from(s); return c.length > n ? c.slice(0, n - 1).join('') + '…' : s; };
const attr = (el, a) => clean(el.getAttribute && el.getAttribute(a));
const tag = el => (el.localName || '').toLowerCase();
const role = el => attr(el, 'role').toLowerCase().split(' ')[0];
const styleOf = el => el.ownerDocument.defaultView ? el.ownerDocument.defaultView.getComputedStyle(el) : null;
const shown = el => el.isConnected && el.getClientRects().length > 0 && (!el.checkVisibility || el.checkVisibility({visibilityProperty: true}));
const inputType = el => tag(el) === 'input' ? (el.type || 'text').toLowerCase() : '';
const editable = el => !!el.isContentEditable && !(el.parentElement && el.parentElement.isContentEditable);
const pointer = el => { const s = styleOf(el); return !!s && s.cursor === 'pointer'; };
const roles = {button: 'button', link: 'link', checkbox: 'checkbox', radio: 'radio', switch: 'switch', tab: 'tab', menuitem: 'menu item',
  menuitemcheckbox: 'checkbox', menuitemradio: 'radio', option: 'option', treeitem: 'tree item', combobox: 'list', textbox: 'field',
  searchbox: 'field', slider: 'slider', spinbutton: 'field'};
const usable = 'a[href],button,input,select,textarea,summary,[role=button],[role=link],[role=checkbox],[role=menuitem],[onclick],[contenteditable]';

// kind is what an element that can be used is called, '' for the rest.
const kind = el => {
  const t = tag(el), r = role(el);
  if (t === 'input') {
    const y = inputType(el);
    if (y === 'hidden') return '';
    if (y === 'checkbox') return r === 'switch' ? 'switch' : 'checkbox';
    if (y === 'radio') return 'radio';
    if (['submit', 'button', 'reset', 'image'].includes(y)) return 'button';
    return y === 'text' ? 'field' : y === 'range' ? 'slider' : y + ' field';
  }
  if (t === 'textarea') return 'field';
  if (t === 'select') return 'list';
  if (t === 'button') return roles[r] || 'button';
  if (t === 'summary' && el.parentElement && tag(el.parentElement) === 'details') return 'button';
  if (t === 'a' && el.hasAttribute('href')) return roles[r] || 'link';
  if (roles[r]) return roles[r];
  if (editable(el)) return 'field';
  if (el.hasAttribute('onclick')) return 'clickable';
  if (!['label', 'html', 'body'].includes(t) && pointer(el) && !(el.parentElement && pointer(el.parentElement))) return 'clickable';
  return '';
};

const ref = el => {
  let id = K.ids.get(el);
  if (!id) { id = 'e' + (++K.n); K.ids.set(el, id); K.els.set(id, new WeakRef(el)); }
  return id;
};
const find = id => { const w = K.els.get(id), el = w && w.deref(); return el && el.isConnected ? el : null; };

// ownText is a label's text without what the fields inside it hold.
const ownText = l => {
  let s = '';
  for (const n of l.childNodes) {
    if (n.nodeType === 3) s += n.data;
    else if (n.nodeType === 1 && !['select', 'textarea', 'script', 'style', 'button'].includes(tag(n))) s += ' ' + ownText(n) + ' ';
  }
  return s;
};
// name is what an element is called on the page.
const name = el => {
  const t = tag(el), y = inputType(el);
  let s = '';
  if (attr(el, 'aria-labelledby')) {
    const root = el.getRootNode();
    s = clean(attr(el, 'aria-labelledby').split(' ').map(i => { const l = root.getElementById && root.getElementById(i); return l ? l.textContent : ''; }).join(' '));
  }
  s = s || attr(el, 'aria-label');
  if (!s && ['submit', 'reset', 'button', 'image'].includes(y)) s = clean(el.value) || attr(el, 'alt') || y;
  if (!s && el.labels) s = clean(Array.from(el.labels).map(ownText).join(' '));
  if (!s && !['input', 'textarea', 'select', 'iframe', 'frame'].includes(t) && !editable(el)) s = clean(el.innerText || el.textContent);
  if (!s) { const i = el.querySelector('img[alt],svg title'); if (i) s = attr(i, 'alt') || clean(i.textContent); }
  return plain(s || attr(el, 'placeholder') || attr(el, 'title') || attr(el, 'name') || clean(el.id));
};
const label = el => kind(el) + ' "' + cut(name(el), 60) + '"';

// secret is why a field is not typed into on another site, '' when it may
// be.
const secret = el => {
  if (!el) return '';
  if (inputType(el) === 'password') return 'password';
  const ac = attr(el, 'autocomplete').toLowerCase();
  if (/(current|new)-password|one-time-code/.test(ac)) return 'password';
  if (/\bcc-/.test(ac)) return 'payment';
  if (!['input', 'textarea', 'select'].includes(tag(el)) && !el.isContentEditable) return '';
  const all = [attr(el, 'name'), clean(el.id), attr(el, 'placeholder'), name(el)].join(' ').replace(/([a-z])([A-Z])/g, '$1 $2').toLowerCase().replace(/[_\-.\[\]]+/g, ' ');
  if (/(card|account) ?(number|num|no)\b|\bcc ?(number|num|no|name|exp|csc|cvc)\b|(credit|debit) ?card|name on card|card ?holder|\bcvv2?\b|\bcvc2?\b|\bcsc\b|security code|\biban\b|sort ?code|routing ?(number|no)|expiry|expiration/.test(all)) return 'payment';
  if (/pass ?(word|code|phrase)|\bpwd\b|\bpasswd\b|\botp\b|\bpin\b|verification code/.test(all)) return 'password';
  return '';
};
// active is the element with the focus, down through frames and shadow
// roots; a frame of another site is itself the answer.
const active = () => {
  let el = document.activeElement;
  for (let i = 0; el && i < 50; i++) {
    let next = null;
    if (el.shadowRoot) next = el.shadowRoot.activeElement;
    else if (tag(el) === 'iframe' || tag(el) === 'frame') { try { next = el.contentDocument && el.contentDocument.activeElement; } catch (e) {} }
    if (!next || next === el) break;
    el = next;
  }
  return el;
};
const off = el => { try { return el.matches(':disabled') || attr(el, 'aria-disabled') === 'true'; } catch (e) { return false; } };

// state is what else is worth knowing of an element: what it holds, ticked
// or not, where it leads.
const state = el => {
  const k = kind(el), t = tag(el), y = inputType(el), out = [];
  if (['checkbox', 'radio', 'switch'].includes(k)) {
    out.push(('checked' in el ? el.checked : attr(el, 'aria-checked') === 'true') ? 'ticked' : 'not ticked');
  } else if (t === 'select') {
    const got = Array.from(el.selectedOptions).map(o => plain(o.label)), all = Array.from(el.options).map(o => cut(plain(o.label), 40));
    out.push('= "' + cut(got.join('", "'), 80) + '" of ' + all.slice(0, 12).join(', ') + (all.length > 12 ? ' and ' + (all.length - 12) + ' more' : ''));
  } else if (t === 'input' && !['button', ''].includes(k) || t === 'textarea' || editable(el)) {
    const v = editable(el) ? clean(el.innerText) : y === 'file' ? '' : el.value;
    if (y === 'password') { if (v) out.push('= ' + Array.from(v).length + ' characters'); }
    else if (v) out.push('= "' + cut(plain(v), 80) + '"');
    else if (attr(el, 'placeholder') && plain(attr(el, 'placeholder')) !== name(el)) out.push('hint "' + cut(plain(attr(el, 'placeholder')), 60) + '"');
  }
  if (off(el)) out.push('disabled');
  if (el.readOnly) out.push('read only');
  if (el.required || attr(el, 'aria-required') === 'true') out.push('required');
  let bad = attr(el, 'aria-invalid') === 'true';
  try { bad = bad || el.matches(':user-invalid'); } catch (e) {}
  if (bad) out.push('invalid' + (el.validationMessage ? ': ' + cut(plain(el.validationMessage), 100) : ''));
  if (t === 'summary') out.push(el.parentElement.open ? 'open' : 'closed');
  else if (attr(el, 'aria-expanded')) out.push(attr(el, 'aria-expanded') === 'true' ? 'open' : 'closed');
  if (attr(el, 'aria-selected') === 'true') out.push('selected');
  if (attr(el, 'aria-pressed') === 'true') out.push('pressed');
  if (attr(el, 'aria-current') && attr(el, 'aria-current') !== 'false') out.push('current');
  if (k === 'link' && t === 'a') {
    let to = attr(el, 'href');
    if (el.protocol === 'javascript:') to = '';
    else if (el.protocol !== 'file:') try { const u = new URL(el.href); to = u.origin === location.origin ? u.pathname + u.search + u.hash : u.href; } catch (e) {}
    if (to) out.push('-> ' + cut(plain(to), 80));
  }
  return out.join(' ');
};

// lines is the page as text: a line for each block, with [ref kind "name"
// state] where something can be used.
const lines = labels => {
  const out = [];
  let buf = '', nodes = 0, more = false, prefix = '', inRow = 0;
  const end = d => {
    if (inRow) { buf += ' '; return; }
    const s = buf.replace(/ +/g, ' ').trim(); buf = '';
    if (!s) return;
    if (out.length >= MAXLINES) { more = true; return; }
    out.push('  '.repeat(Math.min(d, 8)) + prefix + s); prefix = '';
  };
  const token = (el, bare) => {
    const id = ref(el), s = state(el);
    if (labels) labels[id] = label(el);
    buf += ' [' + id + ' ' + kind(el) + (bare ? '' : ' "' + cut(name(el), 100) + '"') + (s ? ' ' + s : '') + '] ';
  };
  const kids = (el, d, mute) => { for (const n of (el.shadowRoot || el).childNodes) walk(n, d, mute); };
  const walk = (n, d, mute) => {
    if (++nodes > MAXNODES || out.length >= MAXLINES) { more = true; return; }
    if (n.nodeType === 3) {
      if (!mute) buf += (/^\s/.test(n.data) ? ' ' : '') + plain(n.data) + (/\s$/.test(n.data) ? ' ' : '');
      return;
    }
    if (n.nodeType !== 1) return;
    const t = tag(n), r = role(n);
    if (['script', 'style', 'noscript', 'template', 'head', 'meta', 'link'].includes(t)) return;
    if (t === 'slot' && n.assignedNodes().length) { for (const a of n.assignedNodes()) walk(a, d, mute); return; }
    if (t === 'br') { end(d); return; }
    const st = styleOf(n);
    if (!st || st.display === 'none') return;
    if (attr(n, 'aria-hidden') === 'true' && !n.querySelector(usable)) return;
    const seen = st.visibility === 'visible', k = seen ? kind(n) : '';
    const cell = t === 'td' || t === 'th' || r === 'cell' || r === 'gridcell' || r === 'columnheader';
    const block = !cell && !/^(inline|contents|ruby)/.test(st.display);
    if (block) end(d);
    if (cell) { if (buf.trim()) buf += ' | '; inRow++; }
    if (k) {
      // What is inside is its name already, unless more can be used there.
      const field = ['input', 'select', 'textarea'].includes(t) || editable(n);
      const open = !field && (!!n.querySelector(usable) || k === 'clickable' && clean(n.innerText).length > 100);
      token(n, open);
      if (open) kids(n, d, mute);
    } else if (t === 'iframe' || t === 'frame') {
      let doc = null; try { doc = n.contentDocument; } catch (e) {}
      if (seen && n.getClientRects().length) {
        const title = name(n) ? ' "' + cut(name(n), 60) + '"' : '';
        end(d);
        if (doc && doc.body) { buf += 'frame' + title + ':'; end(d); kids(doc.body, d + 1, mute); end(d + 1); }
        else { let h = ''; try { h = new URL(n.src).host; } catch (e) {} buf += '[frame' + title + (h ? ' of ' + plain(h) : '') + ', not shown]'; end(d); }
      }
    } else if (['img', 'svg', 'canvas', 'video', 'audio'].includes(t)) {
      const inside = t === 'svg' && n.querySelector('title');
      const a = plain(attr(n, 'alt') || attr(n, 'aria-label') || (inside ? inside.textContent : ''));
      if (seen && !mute && (a || !['img', 'svg'].includes(t))) buf += ' [' + (t === 'img' || t === 'svg' ? 'image' : t) + (a ? ' "' + cut(a, 80) + '"' : '') + '] ';
    } else {
      let inner = d, quiet = mute || !seen;
      if (/^h[1-6]$/.test(t)) prefix = '#'.repeat(+t[1]) + ' ';
      else if (t === 'li' || r === 'listitem') prefix = '- ';
      else if (t === 'ul' || t === 'ol') inner = n.closest('li') ? d + 1 : d;
      else if (t === 'dialog' || r === 'dialog' || r === 'alertdialog') { buf += 'dialog:'; end(d); inner = d + 1; }
      else if (t === 'nav' || r === 'navigation') { buf += 'navigation:'; end(d); inner = d + 1; }
      else if (r === 'alert' || r === 'status') prefix = r + ': ';
      else if (t === 'label' && n.control && kind(n.control)) {
        // The field says its label itself; one that is hidden behind its
        // label is listed where the label is.
        quiet = true;
        if (!shown(n.control) && n.control.labels[0] === n) token(n.control);
      }
      kids(n, inner, quiet);
      if (block) { end(inner); prefix = ''; }
    }
    if (cell) inRow--;
    if (block) end(d);
  };
  if (document.body) walk(document.body, 0, false);
  end(0);
  return {lines: out, more};
};

const at = () => ({url: location.href, title: plain(document.title).slice(0, 200), n: K.n});
K.where = at;
K.outline = () => { const labels = {}, o = lines(labels); return {...at(), lines: o.lines, more: o.more, labels}; };
K.mark = () => { K.old = lines(null).lines; return at(); };
// diff gives the lines that are new since mark, and those that went.
K.diff = () => {
  const labels = {}, now = lines(labels).lines, count = new Map(), add = [], went = [];
  for (const l of K.old) count.set(l.trim(), (count.get(l.trim()) || 0) + 1);
  for (const l of now) { const s = l.trim(), c = count.get(s) || 0; if (c) count.set(s, c - 1); else add.push(s); }
  const refs = new Set(add.join(' ').match(/\[e\d+/g) || []);
  for (const [s, c] of count) if (c > 0 && !(s.match(/\[e\d+/g) || []).some(x => refs.has(x))) went.push(s);
  return {...at(), lines: add, went, labels};
};
K.has = text => {
  const w = clean(text).toLowerCase(), all = clean(document.body ? document.body.innerText : '').toLowerCase();
  return {...at(), ok: all.includes(w) || lines(null).lines.some(l => l.toLowerCase().includes(w))};
};

const deepAt = (doc, x, y) => {
  let el = doc.elementFromPoint(x, y);
  for (let i = 0; el && el.shadowRoot && i < 50; i++) { const next = el.shadowRoot.elementFromPoint(x, y); if (!next || next === el) break; el = next; }
  return el;
};
const holds = (t, el) => { for (let n = el; n; n = n.assignedSlot || n.parentNode || n.host) if (n === t) return true; return false; };
const show = el => el.scrollIntoView({block: 'center', inline: 'center', behavior: 'instant'});
const options = el => Array.from(el.options).filter(o => !o.disabled).slice(0, 30).map(o => cut(plain(o.label), 60));

// aim brings an element into view and gives the point to click it at.
K.aim = id => {
  const el = find(id);
  if (!el) return {...at(), gone: true};
  const res = {...at(), label: label(el)};
  if (off(el)) return {...res, disabled: true};
  if (tag(el) === 'select') return {...res, options: options(el)};
  const small = e => { const b = e.getBoundingClientRect(); return b.width < 2 || b.height < 2; };
  let t = el;
  if (el.labels && (!shown(el) || small(el) || +(styleOf(el) || {}).opacity === 0)) t = Array.from(el.labels).find(l => shown(l) && !small(l)) || el;
  if (!shown(t)) return {...res, hidden: true};
  show(t);
  const doc = t.ownerDocument, win = doc.defaultView;
  let over = null;
  for (const b of Array.from(t.getClientRects()).slice(0, 5)) {
    const l = Math.max(b.left, 0), r = Math.min(b.right, win.innerWidth), u = Math.max(b.top, 0), d = Math.min(b.bottom, win.innerHeight);
    if (r <= l || d <= u) continue;
    for (const [fx, fy] of [[.5, .5], [.25, .5], [.75, .5], [.5, .25], [.5, .75]]) {
      let x = l + (r - l) * fx, y = u + (d - u) * fy;
      const hit = deepAt(doc, x, y), lab = hit && hit.closest('label');
      if (hit && (holds(t, hit) || lab && lab.control === el)) {
        for (let w = win; w !== window && w.frameElement; w = w.parent) { const f = w.frameElement, q = f.getBoundingClientRect(); x += q.left + f.clientLeft; y += q.top + f.clientTop; }
        return {...res, x, y, ok: true};
      }
      over = over || hit;
    }
  }
  if (!over) return {...res, hidden: true};
  let by = over; while (by && !kind(by)) by = by.parentElement;
  return {...res, over: by ? label(by) : tag(over) + (clean(over.innerText) ? ' "' + cut(plain(over.innerText), 60) + '"' : '')};
};

// focus puts the cursor in a field, with what it holds selected.
K.focus = id => {
  const el = find(id);
  if (!el) return {...at(), gone: true};
  const res = {...at(), label: label(el), secret: secret(el)}, t = tag(el), y = inputType(el);
  if (off(el)) return {...res, disabled: true};
  if (el.readOnly) return {...res, readonly: true};
  if (t === 'input' ? ['checkbox', 'radio', 'submit', 'button', 'reset', 'image', 'file'].includes(y) : t !== 'textarea' && !el.isContentEditable && !['textbox', 'searchbox', 'combobox', 'spinbutton'].includes(role(el))) return {...res, notext: true};
  show(el);
  if (['date', 'time', 'datetime-local', 'month', 'week', 'color', 'range'].includes(y)) return {...res, ok: true, set: true};
  el.focus();
  if (el.select) el.select();
  else if (el.isContentEditable) el.ownerDocument.getSelection().selectAllChildren(el);
  const now = active();
  return {...res, ok: now === el || holds(el, now), secret: secret(el) || secret(now)};
};
const tell = (el, ...names) => { for (const n of names) el.dispatchEvent(new Event(n, {bubbles: true, composed: true})); };
K.set = (id, text) => {
  const el = find(id), loose = ['range', 'color'];
  if (!el) return {...at(), gone: true};
  el.focus(); el.value = text; tell(el, 'input', 'change');
  return {...at(), ok: el.value === text || loose.includes(inputType(el)), value: plain(el.value)};
};
// choose finds an option of a list by its text or value, and pick picks it.
K.choose = (id, text) => {
  const el = find(id);
  if (!el) return {...at(), gone: true};
  const res = {...at(), label: label(el), secret: secret(el)};
  if (off(el)) return {...res, disabled: true};
  if (tag(el) !== 'select') return {...res, notlist: true};
  const all = Array.from(el.options), want = clean(text), low = want.toLowerCase();
  let o = all.find(o => clean(o.label) === want) || all.find(o => o.value === text) || all.find(o => clean(o.label).toLowerCase() === low);
  if (!o && low) { const some = all.filter(o => clean(o.label).toLowerCase().includes(low)); if (some.length === 1) o = some[0]; }
  if (!o || o.disabled) return {...res, options: options(el)};
  return {...res, ok: true, value: plain(o.label), index: o.index};
};
K.pick = (id, index) => {
  const el = find(id);
  if (!el || !el.options[index]) return {...at(), gone: true};
  show(el); el.focus(); el.options[index].selected = true; tell(el, 'input', 'change');
  return {...at(), ok: true};
};
// focused says what a key press goes to; with a ref it goes there first.
K.focused = id => {
  if (id) { const el = find(id); if (!el) return {...at(), gone: true}; show(el); el.focus(); }
  const el = active(), t = el ? tag(el) : '';
  if (!el || t === 'body') return at();
  return {...at(), label: kind(el) ? label(el) : '', secret: secret(el), frame: t === 'iframe' || t === 'frame'};
};
K.scroll = (to, id, px, anchor) => {
  if (id) { const el = find(id); if (!el) return {...at(), gone: true}; show(el); return {...at(), ok: true, label: label(el)}; }
  const root = document.scrollingElement || document.documentElement;
  if (anchor) {
    const el = document.getElementById(anchor) || document.getElementsByName(anchor)[0];
    if (!el) return {...at(), gone: true};
    const was = root.scrollTop;
    el.scrollIntoView({block: 'start', behavior: 'instant'});
    return {...at(), ok: true, from: Math.round(was), top: Math.round(root.scrollTop), height: Math.round(root.scrollHeight), view: Math.round(window.innerHeight)};
  }
  let box = root;
  if (root.scrollHeight <= window.innerHeight + 1) {
    for (let n = document.elementFromPoint(window.innerWidth / 2, window.innerHeight / 2); n; n = n.parentElement) {
      if (n.scrollHeight > n.clientHeight + 1 && /auto|scroll/.test(styleOf(n).overflowY)) { box = n; break; }
    }
  }
  const view = box === root ? window.innerHeight : box.clientHeight, was = box.scrollTop, step = px > 0 ? px : view * .8;
  box.scrollTo({top: to === 'top' ? 0 : to === 'bottom' ? box.scrollHeight : was + (to === 'up' ? -1 : 1) * step, behavior: 'instant'});
  return {...at(), ok: Math.abs(box.scrollTop - was) >= 1, from: Math.round(was), top: Math.round(box.scrollTop), height: Math.round(box.scrollHeight), view: Math.round(view)};
};
// walkTo scrolls the page to y (a full picture walks the page first, so
// what shows only once scrolled to is drawn) and says where it is.
K.walkTo = y => {
  const root = document.scrollingElement || document.documentElement;
  root.scrollTo({top: y, behavior: 'instant'});
  return {...at(), top: Math.round(root.scrollTop), height: Math.round(Math.max(root.scrollHeight, document.body ? document.body.scrollHeight : 0)), view: innerHeight};
};
// view is the page's height and what covers what is in view: a layer
// fixed over the page (an open menu, a dialog, a banner), or held in a
// sticky header, with the page under it, over three tenths of the view or
// more. A fixed layer with nothing under it is the page itself (an app, a
// game).
K.view = () => {
  const root = document.scrollingElement || document.documentElement, W = innerWidth, H = innerHeight;
  const res = {...at(), height: Math.round(Math.max(root.scrollHeight, document.body ? document.body.scrollHeight : 0)), view: H, across: W, top: Math.round(root.scrollTop)};
  const layer = el => {
    let found = null;
    for (let n = el; n && n.nodeType === 1 && n !== document.body && n !== document.documentElement; n = n.parentElement || (n.getRootNode().host || null)) {
      const s = styleOf(n);
      if (s && (s.position === 'fixed' || s.position === 'sticky') && !(+s.zIndex < 0) || tag(n) === 'dialog' && n.open || attr(n, 'aria-modal') === 'true') found = n;
    }
    return found;
  };
  const hits = new Map();
  for (let i = 0; i < 6; i++) for (let j = 0; j < 6; j++) {
    const x = W * (i + .5) / 6, y = H * (j + .5) / 6, top = deepAt(document, x, y), l = top && layer(top);
    if (l && document.elementsFromPoint(x, y).some(e => !l.contains(e) && !e.contains(l))) hits.set(l, (hits.get(l) || 0) + 1);
  }
  let over = null, most = 0;
  for (const [l, n] of hits) if (n > most) { over = l; most = n; }
  if (over && most >= 11) {
    const cls = over.classList && over.classList.length ? '.' + over.classList[0] : '';
    res.over = tag(over) + (over.id ? '#' + plain(over.id) : plain(cls));
    res.share = Math.round(most * 100 / 36);
  }
  if (W <= 480) res.tight = tight(root, W);
  return res;
};
// tight is what a page laid out at a phone's width does not fit there: how
// far it runs past the view's right edge, and the blocks of text under half
// the view's width, wrapped, with a block beside them (a row that did not
// stack), the first few.
const tight = (root, W) => {
  const out = [], past = Math.round(root.scrollWidth - W);
  if (past > 1) out.push('the page is ' + (W + past) + ' px wide, so it scrolls sideways by ' + past + ' px');
  const beside = el => {
    for (let n = el; n.parentElement && n !== document.body; n = n.parentElement) {
      const r = n.getBoundingClientRect();
      if (r.width >= W * .9) return null;
      for (const s of n.parentElement.children) {
        const q = s.getBoundingClientRect();
        if (s === n || q.width < 1 || q.height < 1 || !shown(s)) continue;
        if (Math.min(r.bottom, q.bottom) - Math.max(r.top, q.top) > Math.min(r.height, q.height) / 2 && (q.right <= r.left + 1 || q.left >= r.right - 1)) return q;
      }
    }
    return null;
  };
  let n = 0, looked = 0;
  for (const el of document.querySelectorAll('h1,h2,h3,p')) {
    if (++looked > 400) break;
    const r = el.getBoundingClientRect(), text = plain(el.innerText);
    if (text.length < 12 || r.width < 1 || r.width >= W / 2 || !shown(el)) continue;
    const s = styleOf(el), line = s && parseFloat(s.lineHeight) || (s && parseFloat(s.fontSize) || 16) * 1.2;
    const q = r.height >= line * 1.8 && beside(el); // wrapped, beside another
    if (q && ++n <= 3) out.push(tag(el) + ' "' + cut(text, 40) + '" is ' + Math.round(r.width) + ' px wide, beside a block ' + Math.round(q.width) + ' px wide');
  }
  if (n > 3) out.push((n - 3) + ' more blocks of text so');
  return out;
};
return K;
}`
