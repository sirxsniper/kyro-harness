// Text fields as items carry them: the text itself, or a file (a blob) for
// a text over 256 KB, shown by its preview until it is asked for whole.

import type { BlobRef, TextOrBlob } from "../../lib/contract";

export function isBlob(t: unknown): t is BlobRef {
  return !!t && typeof t === "object" && typeof (t as BlobRef).blob === "string";
}

/** What can be shown at once: the text, or a blob's preview. */
export function shown(t: TextOrBlob | undefined): string {
  if (t === undefined || t === null) return "";
  if (typeof t === "string") return t;
  return t.preview ?? "";
}

export function blobUrl(sha: string, type?: string): string {
  return `/kd/blob/${sha}${type ? `?type=${encodeURIComponent(type)}` : ""}`;
}

const cache = new Map<string, Promise<string>>();

/** The whole text of a field (a blob is read once). */
export function whole(t: TextOrBlob | undefined): Promise<string> {
  if (!isBlob(t)) return Promise.resolve(shown(t));
  let p = cache.get(t.blob);
  if (!p) {
    p = fetch(blobUrl(t.blob, "text/plain")).then((r) => (r.ok ? r.text() : t.preview ?? ""), () => t.preview ?? "");
    cache.set(t.blob, p);
  }
  return p;
}

/** A text's lines: a newline ends a line, so a trailing one starts no empty
 * line of its own ("5\n" is one line). */
export function linesOf(t: string): string[] {
  if (!t) return [];
  return t.replace(/\r?\n$/, "").split(/\r?\n/);
}

// What the shell tool adds for the model (tools/shell.go), left out of a
// command's preview as the terminal leaves it out (tui/render.go kyroLine).
const kyroAlways = ["The command failed.", "[output was long"];
const kyroFailed = ["The command timed out", "The command was stopped because", "Verify failed.", "All checks passed", "Verify stopped to read"];

/** A command's output as the lines worth reading (the terminal's
 * outputLines): no "exit_code: N", no stdout:/stderr: markers, no blank
 * lines, nothing Kyro added for the model. */
export function commandLines(out: string, failed: boolean): string[] {
  const lines: string[] = [];
  for (const l of out.split(/\r?\n/)) {
    if (l.startsWith("exit_code:") || l === "stdout:" || l === "stderr:") continue;
    if (kyroAlways.some((p) => l.startsWith(p))) continue;
    if (failed && (kyroFailed.some((p) => l.startsWith(p)) || l.includes("is not held any more"))) continue;
    if (!l.trim()) continue;
    lines.push(l);
  }
  return lines;
}

/** An output line that says what failed (not a summary such as
 * "1 failed | 34 passed"): drawn in the error colour. */
export function failLine(line: string): boolean {
  return /^\s*(FAIL|FAILED|✗|✕|×|Error\b|ERROR\b|error(\[|:)|panic|expected\b|AssertionError|not ok\b)/.test(line);
}

/** The model's reasoning sent inside its reply as a leading <think> block:
 * the thought, whether it is closed, and the reply after it. */
export function splitThink(text: string): { think?: string; closed: boolean; reply: string } {
  const m = /^\s*<(think|thinking|thought)>/i.exec(text);
  if (!m) return { closed: true, reply: text };
  const rest = text.slice(m[0].length);
  const end = new RegExp(`</${m[1]}>`, "i").exec(rest);
  if (!end) return { think: rest, closed: false, reply: "" };
  return { think: rest.slice(0, end.index), closed: true, reply: rest.slice(end.index + end[0].length).replace(/^\s+/, "") };
}
