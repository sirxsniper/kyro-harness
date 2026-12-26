// The engine's numbered diffs (tool rows, permission previews, the changes
// view): each line is "+12 text", "-12 text" or " 12 text"; " … " starts a
// new hunk; " … N more changed lines" says what was left out. Word
// highlights pair each removed line with the added line in the same place
// of the run that follows it.

export interface DiffLine {
  kind: "add" | "del" | "ctx" | "gap" | "more";
  num?: number;
  text: string;
  /** Changed spans [start, end) of text, for word highlights. */
  marks?: [number, number][];
}

const lineRE = /^([ +-])(\d+) ?(.*)$/;

export function parseDiff(src: string): DiffLine[] {
  const out: DiffLine[] = [];
  for (const raw of src.split("\n")) {
    if (raw === "") continue;
    const more = /^ … (\d+) more changed lines?/.exec(raw);
    if (more) {
      out.push({ kind: "more", text: `… ${more[1]} more changed lines` });
      continue;
    }
    if (/^ …\s*$/.test(raw) || raw.trim() === "…") {
      out.push({ kind: "gap", text: "…" });
      continue;
    }
    const m = lineRE.exec(raw);
    if (!m) {
      out.push({ kind: "ctx", text: raw });
      continue;
    }
    out.push({ kind: m[1] === "+" ? "add" : m[1] === "-" ? "del" : "ctx", num: Number(m[2]), text: m[3] });
  }
  pairWords(out);
  return out;
}

/** Marks the changed words of each - / + pair in every run of changes. */
function pairWords(lines: DiffLine[]): void {
  let i = 0;
  while (i < lines.length) {
    if (lines[i].kind !== "del") {
      i++;
      continue;
    }
    const dels: DiffLine[] = [];
    while (i < lines.length && lines[i].kind === "del") dels.push(lines[i++]);
    const adds: DiffLine[] = [];
    while (i < lines.length && lines[i].kind === "add") adds.push(lines[i++]);
    for (let k = 0; k < Math.min(dels.length, adds.length); k++) {
      const [a, b] = wordMarks(dels[k].text, adds[k].text);
      if (a) dels[k].marks = a;
      if (b) adds[k].marks = b;
    }
  }
}

function tokens(s: string): string[] {
  return s.match(/\w+|\s+|[^\w\s]/g) ?? [];
}

/** The spans that differ between two lines (LCS over words); undefined when
 * the lines are too unlike for highlights to help. */
export function wordMarks(a: string, b: string): [[number, number][] | undefined, [number, number][] | undefined] {
  if (a.length > 600 || b.length > 600) return [undefined, undefined];
  const x = tokens(a);
  const y = tokens(b);
  if (x.length * y.length > 40000) return [undefined, undefined];
  const n = x.length;
  const m = y.length;
  const dp: Uint16Array[] = Array.from({ length: n + 1 }, () => new Uint16Array(m + 1));
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) dp[i][j] = x[i] === y[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
  const keepA = new Array<boolean>(n).fill(false);
  const keepB = new Array<boolean>(m).fill(false);
  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (x[i] === y[j]) {
      keepA[i++] = true;
      keepB[j++] = true;
    } else if (dp[i + 1][j] >= dp[i][j + 1]) i++;
    else j++;
  }
  const words = (t: string[]) => t.filter((w) => w.trim() !== "").length;
  const same = x.filter((w, k) => keepA[k] && w.trim() !== "").length;
  // mostly different lines: a whole-line band says it better
  if (same === 0 || same < Math.min(words(x), words(y)) * 0.3) return [undefined, undefined];
  return [spans(x, keepA), spans(y, keepB)];
}

function spans(toks: string[], keep: boolean[]): [number, number][] {
  const out: [number, number][] = [];
  let pos = 0;
  for (let k = 0; k < toks.length; k++) {
    const len = toks[k].length;
    if (!keep[k] && toks[k].trim() !== "") {
      const last = out[out.length - 1];
      if (last && last[1] === pos) last[1] = pos + len;
      else out.push([pos, pos + len]);
    } else if (!keep[k] && out.length && out[out.length - 1][1] === pos) {
      // spaces between two changed words join them
      const nextChanged = k + 1 < toks.length && !keep[k + 1];
      if (nextChanged) out[out.length - 1][1] = pos + len;
    }
    pos += len;
  }
  return out;
}

/** The changed lines in a diff (for the "… N more lines" fold). */
export function changedCount(lines: DiffLine[]): number {
  return lines.filter((l) => l.kind === "add" || l.kind === "del").length;
}
