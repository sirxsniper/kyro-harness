// The bench's result card (design spec 7): the engine prints it as a box
// (internal/tui/bench.go benchCard: a title with how it ended, the prompt,
// then 12-column labels and their values wrapped under them); the window
// reads it back into its parts and draws the card. Plain data, so the
// tests read it without a window.

export interface BenchCard {
  /** The test's name, and its category when the title had room for it. */
  name: string;
  category?: string;
  state: "finished" | "stopped" | "failed";
  /** The prompt, when the card was printed whole. */
  prompt?: string;
  rows: { label: string; value: string }[];
}

const LABEL = 12;
const LABELS = new Set(["Outcome", "Score", "Time", "Model", "Calls", "Tokens", "Questions", "Refused", "Tool errors", "Files", "Folder", "Checks", "Try it", "Report", "Last run"]);
const STATES: Record<string, BenchCard["state"]> = { Finished: "finished", Stopped: "stopped", Failed: "failed" };

/** The card's parts, or undefined when text is not a bench result card. */
export function parseBenchCard(text: string): BenchCard | undefined {
  text = text.replace(/^(?:[ \t]*\n)+/, "").trimEnd();
  if (!text.trimStart().startsWith("╭") || !text.includes("BENCH")) return undefined;
  const lines = text.split("\n").map((l) => l.trimStart());
  // The box: ╭───╮, then "│ row │" lines, then ╰───╯; inside, one space either side.
  const inner = lines[0].trimEnd().length - 4;
  if (inner < 20 || !/^╰─+╯$/.test(lines[lines.length - 1].trim())) return undefined;
  const body = lines.slice(1, -1).map((l) => l.replace(/^│ ?/, "").replace(/ ?│\s*$/, "").trimEnd());
  const head = /^BENCH {2}(.*?) {2,}[✓■✗] (Finished|Stopped|Failed)$/.exec(body[0] ?? "");
  if (!head) return undefined;
  const card: BenchCard = { name: head[1].trim(), state: STATES[head[2]], rows: [] };
  const cut = card.name.lastIndexOf(" · ");
  if (cut > 0) {
    card.category = card.name.slice(cut + 3);
    card.name = card.name.slice(0, cut);
  }
  let i = 1;
  // A whole card has the prompt next, up to a blank line.
  const blank = body.indexOf("", 1);
  if (blank > 1 && !body.slice(1, blank).some(isRow)) {
    card.prompt = joinWrapped(body.slice(1, blank), inner);
    i = blank + 1;
  } else if (body[1] === "") i = 2;
  // Rows: a label in 12 columns, its value wrapped under it.
  const width = inner - LABEL;
  let last = ""; // the row's last line as printed
  for (; i < body.length; i++) {
    const l = body[i];
    const piece = l.slice(LABEL);
    if (isRow(l)) {
      card.rows.push({ label: l.slice(0, LABEL).trim(), value: piece.trim() });
    } else if (l.startsWith(" ".repeat(LABEL)) && card.rows.length) {
      const row = card.rows[card.rows.length - 1];
      row.value += (broken(last, width) ? "" : " ") + piece.trim();
    } else continue;
    last = piece;
  }
  return card.rows.length ? card : undefined;
}

/** A line the wrap broke inside a word: only a word longer than the row is
 * cut (its pieces fill the row and hold no space); words wrap at spaces. */
function broken(line: string, width: number): boolean {
  return line.length >= width && !line.includes(" ");
}

function isRow(l: string): boolean {
  return LABELS.has(l.slice(0, LABEL).trim()) && l.charAt(LABEL - 1) === " " && l.charAt(LABEL) !== " ";
}

/** Lines wrapped at width joined again: after a long word broken in the
 * middle no space is put back, else a space. */
function joinWrapped(lines: string[], width: number): string {
  let out = "";
  for (const [k, l] of lines.entries()) out += k === 0 ? l : (broken(lines[k - 1], width) ? "" : " ") + l;
  return out;
}

/** The folder a run's card names (tildified: "~\…\bench\runs\<run>"), as
 * a full path: the run the desktop part has, or an earlier one in the same
 * runs folder (each run is a folder of its own there). */
export function benchFolder(shown: string, known?: string): string {
  if (!known) return shown;
  const parts = (p: string) => p.split(/[\\/]/).filter(Boolean);
  const sp = parts(shown);
  const kp = parts(known);
  if (sp.at(-1) === kp.at(-1)) return known;
  const run = sp.at(-1);
  const last = kp.at(-1);
  if (run && last && sp.length >= 2 && kp.length >= 2 && sp.at(-2) === kp.at(-2)) {
    const trimmed = known.replace(/[\\/]+$/, "");
    const sep = known.includes("\\") ? "\\" : "/";
    return trimmed.slice(0, trimmed.length - last.length).replace(/[\\/]+$/, "") + sep + run;
  }
  return shown;
}

/** A file the card's "Try it" or "Report" names in the run's folder
 * ("index.html in the folder", "report.html, opened in a second tab"). */
export function namedFile(value: string): string | undefined {
  const m = /^([\w./\\-]+\.[a-z0-9]+)(?:,| in the folder| ·|$)/i.exec(value.trim());
  return m ? m[1] : undefined;
}
