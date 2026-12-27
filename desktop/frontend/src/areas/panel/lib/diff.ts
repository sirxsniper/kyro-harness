// The "numbered" diffs the engine sends (desktop.changes, tool rows): each
// line is its sign (+, - or a space), its line number and its text, and
// " … " starts a hunk. Here they become hunks with word highlights (a -
// line paired with the + line after it), and a unified patch for "Copy as
// patch".

export interface Seg {
  text: string;
  /** Changed against the paired line. */
  hl: boolean;
}

export interface DiffLine {
  sign: " " | "+" | "-";
  /** The line's number: the old file's for -, the new file's otherwise; 0 when not given. */
  n: number;
  text: string;
  /** Word highlights, when the line has a pair that differs in part. */
  segs?: Seg[];
}

export interface Hunk {
  /** Its line in the new file (the first numbered line). */
  line: number;
  lines: DiffLine[];
  added: number;
  removed: number;
}

const lineRe = /^([ +\-])(\d+)(?: (.*))?$/s;

/** The hunks of a numbered diff, word highlights included. */
export function parseNumbered(diff: string): Hunk[] {
  const hunks: Hunk[] = [];
  let cur: Hunk | undefined;
  for (const raw of diff.split("\n")) {
    const l = raw.replace(/\r$/, "");
    if (l.trim() === "…") {
      cur = { line: 0, lines: [], added: 0, removed: 0 };
      hunks.push(cur);
      continue;
    }
    if (l === "" && !cur) continue;
    if (!cur) {
      cur = { line: 0, lines: [], added: 0, removed: 0 };
      hunks.push(cur);
    }
    const m = lineRe.exec(l);
    const line: DiffLine = m ? { sign: m[1] as DiffLine["sign"], n: Number(m[2]), text: m[3] ?? "" } : { sign: " ", n: 0, text: l };
    if (line.sign === "+") cur.added++;
    if (line.sign === "-") cur.removed++;
    if (!cur.line && line.n && line.sign !== "-") cur.line = line.n;
    cur.lines.push(line);
  }
  for (const h of hunks) {
    if (!h.line) h.line = h.lines.find((l) => l.n)?.n ?? 0;
    highlightWords(h.lines);
  }
  return hunks.filter((h) => h.lines.length > 0);
}

/** Pairs each run of - lines with the + lines after it and marks the words that differ. */
export function highlightWords(lines: DiffLine[]): void {
  let i = 0;
  while (i < lines.length) {
    if (lines[i].sign !== "-") {
      i++;
      continue;
    }
    let j = i;
    while (j < lines.length && lines[j].sign === "-") j++;
    let k = j;
    while (k < lines.length && lines[k].sign === "+") k++;
    const pairs = Math.min(j - i, k - j);
    for (let p = 0; p < pairs; p++) {
      const [a, b] = wordDiff(lines[i + p].text, lines[j + p].text);
      if (a && b) {
        lines[i + p].segs = a;
        lines[j + p].segs = b;
      }
    }
    i = k;
  }
}

const tokenRe = /\s+|[A-Za-z0-9_$]+|[^\sA-Za-z0-9_$]/g;
const maxTokens = 400;

/** The two lines as segments with the differing words marked; undefined
 * when they share too little for word marks to help (or are too long). */
export function wordDiff(a: string, b: string): [Seg[], Seg[]] | [undefined, undefined] {
  const x = a.match(tokenRe) ?? [];
  const y = b.match(tokenRe) ?? [];
  if (x.length > maxTokens || y.length > maxTokens || (x.length === 0 && y.length === 0)) return [undefined, undefined];
  // Longest common subsequence of tokens.
  const n = x.length;
  const m = y.length;
  const dp = new Uint16Array((n + 1) * (m + 1));
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      dp[i * (m + 1) + j] = x[i] === y[j] ? dp[(i + 1) * (m + 1) + j + 1] + 1 : Math.max(dp[(i + 1) * (m + 1) + j], dp[i * (m + 1) + j + 1]);
    }
  }
  const keepX = new Array<boolean>(n).fill(false);
  const keepY = new Array<boolean>(m).fill(false);
  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (x[i] === y[j]) {
      keepX[i++] = true;
      keepY[j++] = true;
    } else if (dp[(i + 1) * (m + 1) + j] >= dp[i * (m + 1) + j + 1]) i++;
    else j++;
  }
  const same = keepX.reduce((s, k, idx) => (k && x[idx].trim() ? s + x[idx].length : s), 0);
  const total = Math.max(a.trim().length, b.trim().length, 1);
  if (same / total < 0.4 || (same === a.trim().length && same === b.trim().length)) return [undefined, undefined];
  return [segments(x, keepX), segments(y, keepY)];
}

function segments(tokens: string[], keep: boolean[]): Seg[] {
  const out: Seg[] = [];
  tokens.forEach((t, idx) => {
    // Space between two changed words reads as one change.
    const hl = !keep[idx] && !(t.trim() === "" && !(keep[idx - 1] === false && keep[idx + 1] === false));
    const last = out[out.length - 1];
    if (last && last.hl === hl) last.text += t;
    else out.push({ text: t, hl });
  });
  return out;
}

export interface PatchFile {
  path: string;
  old?: string;
  new?: boolean;
  deleted?: boolean;
  binary?: boolean;
  diff: string;
}

/** A unified patch of the files (git's form), from their numbered diffs. */
export function buildPatch(files: PatchFile[]): string {
  const out: string[] = [];
  for (const f of files) {
    const from = (f.old ?? f.path).replace(/\\/g, "/");
    const to = f.path.replace(/\\/g, "/");
    out.push(`diff --git a/${from} b/${to}`);
    if (f.new) out.push("new file mode 100644");
    if (f.deleted) out.push("deleted file mode 100644");
    if (f.binary) {
      out.push(`Binary files ${f.new ? "/dev/null" : "a/" + from} and ${f.deleted ? "/dev/null" : "b/" + to} differ`);
      continue;
    }
    out.push(f.new ? "--- /dev/null" : `--- a/${from}`);
    out.push(f.deleted ? "+++ /dev/null" : `+++ b/${to}`);
    let delta = 0;
    for (const h of parseNumbered(f.diff)) {
      const first = h.lines[0];
      let a: number;
      let b: number;
      if (first.sign === "-") {
        a = first.n;
        b = a + delta;
      } else {
        b = first.n;
        a = b - delta;
      }
      const oldCount = h.lines.filter((l) => l.sign !== "+").length;
      const newCount = h.lines.filter((l) => l.sign !== "-").length;
      const oldStart = oldCount === 0 ? Math.max(a - 1, 0) : a;
      const newStart = newCount === 0 ? Math.max(b - 1, 0) : b;
      out.push(`@@ -${oldStart},${oldCount} +${newStart},${newCount} @@`);
      for (const l of h.lines) out.push(l.sign + l.text);
      delta += h.added - h.removed;
    }
  }
  return out.join("\n") + "\n";
}
