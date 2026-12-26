// The message box's text rules: the "@" word at the caret, long pastes,
// mentions with line ranges, fuzzy file matches with their matched
// letters. Plain functions, tested in text.test.ts.

/** The "@word" the caret is in: its start (the "@"), end and query. */
export function mentionAt(text: string, caret: number): { start: number; end: number; query: string } | undefined {
  let i = caret - 1;
  while (i >= 0 && !/\s/.test(text[i])) {
    if (text[i] === "@") {
      // an "@" inside a word (an address) is not a mention
      if (i > 0 && !/\s/.test(text[i - 1])) return undefined;
      let end = caret;
      while (end < text.length && !/\s/.test(text[end])) end++;
      const query = text.slice(i + 1, caret).replace(/^"/, "");
      return { start: i, end, query };
    }
    i--;
  }
  return undefined;
}

/** The text cut where a mention (@path, @"path with spaces") starts and
 * ends, for the box's chip-styled tokens. An "@" inside a word (an
 * address) is not a mention. */
export function mentionRuns(text: string): { t: string; at: boolean }[] {
  const out: { t: string; at: boolean }[] = [];
  const re = /(^|\s)(@"[^"\n]*"?|@[^\s"]+)/g;
  let last = 0;
  for (let m = re.exec(text); m; m = re.exec(text)) {
    const start = m.index + m[1].length;
    if (start > last) out.push({ t: text.slice(last, start), at: false });
    out.push({ t: m[2], at: true });
    last = start + m[2].length;
  }
  if (last < text.length) out.push({ t: text.slice(last), at: false });
  return out;
}

/** A paste the box turns into a chip: more than 12 lines, more than 1,000
 * characters, or any tab (the terminal's rule). */
export function isLongPaste(text: string): boolean {
  if (text.includes("\t")) return true;
  if (text.length > 1000) return true;
  let lines = 1;
  for (let i = 0; i < text.length; i++) if (text.charCodeAt(i) === 10 && ++lines > 12) return true;
  return false;
}

export function lineCount(text: string): number {
  if (!text) return 0;
  let n = 1;
  for (let i = 0; i < text.length; i++) if (text.charCodeAt(i) === 10) n++;
  return text.endsWith("\n") ? n - 1 : n;
}

/** "@web/settings.css#20-45", quoted when the path has a space. */
export function mention(path: string, range?: string): string {
  const p = path.replace(/\\/g, "/");
  const r = range ? "#" + range : "";
  return /[\s"]/.test(p) ? `@"${p.replace(/"/g, "")}${r}"` : `@${p}${r}`;
}

/** "settings.css#20-45" → {path, range: "20-45"}; a range must be N or N-M. */
export function splitRange(q: string): { path: string; range?: string } {
  const m = /^(.*)#(\d+(?:-\d+)?)?$/.exec(q);
  if (!m) return { path: q };
  return { path: m[1], range: m[2] };
}

/** A project file in the @ list or the Attach search: its path, its
 * matched letters and its size ("2.4 KB") when known. */
export interface FileRow {
  path: string;
  hits: number[];
  detail?: string;
}

/** A file path matched against a query: the score (lower is better) and
 * the matched letters of its name (for the cyan letters), or undefined. */
export function fuzzy(path: string, query: string): { score: number; hits: number[] } | undefined {
  const q = query.toLowerCase();
  if (!q) return { score: 0, hits: [] };
  const p = path.toLowerCase();
  const nameAt = Math.max(p.lastIndexOf("/"), p.lastIndexOf("\\")) + 1;
  const inName = p.indexOf(q, nameAt);
  if (inName >= 0) return { score: inName - nameAt, hits: range(inName, q.length) };
  const anywhere = p.indexOf(q);
  if (anywhere >= 0) return { score: 100 + anywhere, hits: range(anywhere, q.length) };
  const hits: number[] = [];
  let j = 0;
  for (let i = 0; i < p.length && j < q.length; i++) {
    if (p[i] === q[j]) {
      hits.push(i);
      j++;
    }
  }
  if (j < q.length) return undefined;
  return { score: 1000 + (hits[hits.length - 1] - hits[0]), hits };
}

function range(from: number, n: number): number[] {
  return Array.from({ length: n }, (_, i) => from + i);
}

/** A path split for the list: its name (with the hits that fall in it, as
 * runs) and its folder. */
export function splitPath(path: string, hits: number[]): { name: { t: string; hit: boolean }[]; dir: string } {
  const p = path.replace(/\\/g, "/");
  const at = p.lastIndexOf("/") + 1;
  const dir = p.slice(0, at);
  const set = new Set(hits);
  const name: { t: string; hit: boolean }[] = [];
  for (let i = at; i < p.length; i++) {
    const hit = set.has(i);
    const last = name[name.length - 1];
    if (last && last.hit === hit) last.t += p[i];
    else name.push({ t: p[i], hit });
  }
  return { name, dir };
}

/** UTF-8 text as base64 (attachData takes base64). */
export function textBase64(text: string): string {
  return bytesBase64(new TextEncoder().encode(text));
}

export function bytesBase64(bytes: Uint8Array): string {
  let s = "";
  const step = 0x8000;
  for (let i = 0; i < bytes.length; i += step) s += String.fromCharCode(...bytes.subarray(i, i + step));
  return btoa(s);
}

const pictureTypes = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);

export function isPicture(mime: string): boolean {
  return pictureTypes.has(mime.toLowerCase());
}
