// What a session's row, title and status say about it, from its state parts.

import type { Session } from "../../lib/session/store.svelte";
// the prompts area's own record of the boxes another area draws (not its
// index: that would bring the area in with the app's state)
import { drawnElsewhere } from "../prompts/held.svelte";

export type Mark = "working" | "needs" | "done" | "ended" | "";

/** Kyro waits for the user's answer: a permission card or a question Kyro
 * raised (the engine's needs_you), which the conversation docks. A picker
 * the user opened (rewind, fork, the bench, a model, a setting's row) and a
 * box Settings or the first run draws and answers itself are not that. */
export function needsYou(s: Session | undefined): boolean {
  if (!s || s.info.state === "ended" || s.bye) return false;
  return s.prompts.some((p) => (p.kind === "permission" || p.kind === "question") && !drawnElsewhere(p.id));
}

/** The rail's mark: working (spinner), needs you (amber dot), done and not
 * seen yet (check), ended, or nothing (its age shows). */
export function mark(s: Session | undefined): Mark {
  if (!s) return "";
  if (s.info.state === "ended" || s.bye) return "ended";
  const title = s.t.state.desktop?.title?.state;
  if (needsYou(s)) return "needs";
  if (title === "working" || s.status?.state === "working") return "working";
  if (title === "done") return "done";
  return "";
}

/** A session's name from the title Kyro gave it (its first message): a
 * message that ran a command names the session by what it asked ("/plan
 * make the page faster" → "Make the page faster"), or by the command alone
 * ("/plan" → "Plan") until Kyro names it. */
export function sessionName(raw: string | undefined): string {
  const t = (raw ?? "").trim();
  const m = /^\/([\w:.-]+)(?:\s+([\s\S]*))?$/.exec(t);
  if (!m) return t;
  const rest = (m[2] ?? "").trim();
  const said = rest || m[1].replace(/^skill:/, "");
  return said.charAt(0).toUpperCase() + said.slice(1);
}

/** Whether a turn runs now (the logo's band, the spinners). */
export function working(s: Session | undefined): boolean {
  return !!s && s.info.state !== "ended" && s.status?.state === "working" && !s.prompt;
}

/** Two paths name the same folder (Windows: any case, either slash). */
export function sameFolder(a: string | undefined, b: string | undefined): boolean {
  if (!a || !b) return false;
  const n = (p: string) => p.replace(/[\\/]+$/, "").replace(/\\/g, "/").toLowerCase();
  return n(a) === n(b);
}
