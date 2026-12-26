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

/** A guidance line as the terminal writes it (design spec 7): "guidance ·
 * the same command failed twice". */
export function guideLine(label: string | undefined): string {
  const l = (label ?? "").trim();
  return !l ? "guidance" : /^guidance\b/i.test(l) ? l : "guidance · " + l;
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
