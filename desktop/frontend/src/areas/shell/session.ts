// What a session's row, title and status say about it, from its state parts.

import type { Session } from "../../lib/session/store.svelte";
// the prompts area's own record of the boxes another area draws (not its
// index: that would bring the area in with the app's state)
import { drawnElsewhere } from "../prompts/held.svelte";
import { kyroAsks } from "../prompts/logic";

export type Mark = "working" | "needs" | "done" | "ended" | "";

/** Kyro waits for the user's answer: a permission card, a question Kyro
 * raised or the folder's trust question (the engine's needs_you). A picker
 * the user opened (rewind, fork, the bench, a model, a setting's row) and a
 * box Settings or the first run draws and answers itself are not that. */
export function needsYou(s: Session | undefined): boolean {
  if (!s || s.info.state === "ended" || s.bye) return false;
  return s.prompts.some((p) => kyroAsks(p) && !drawnElsewhere(p.id));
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
 * message that ran one of the session's commands names the session by what
 * it asked ("/plan make the page faster" → "Make the page faster", a plan's
 * name before a colon left out: "/plan keep: dark mode…" → "Dark mode…"),
 * or by the command alone ("/plan" → "Plan") until Kyro names it. A first
 * word that is no command of the session's ("/usr is full") stays as it is. */
export function sessionName(raw: string | undefined, commands?: { name: string; aliases?: string[] }[]): string {
  const t = (raw ?? "").trim();
  const m = /^\/([\w:.-]+)(?:\s+([\s\S]*))?$/.exec(t);
  if (!m) return t;
  const name = m[1];
  if (commands?.length && !name.startsWith("skill:") && !commands.some((c) => c.name === name || c.aliases?.includes(name))) return t;
  let rest = (m[2] ?? "").trim();
  if (name === "plan") rest = rest.replace(/^[\w-]+:\s+(?=\S)/, "");
  const said = rest || name.replace(/^skill:/, "");
  return said.charAt(0).toUpperCase() + said.slice(1);
}

/** Whether a turn runs now (the logo's band, the spinners). */
export function working(s: Session | undefined): boolean {
  return !!s && s.info.state !== "ended" && s.status?.state === "working" && !s.prompt;
}

/** An end the user did not choose, in plain words ("Kyro stopped
 * unexpectedly (exit status 1)."); "" for an end that was asked for: Quit,
 * closed (why "closed"), ended while idle, or the engine closing as it was
 * told (/exit, the trust question answered no), which the window gets as
 * why "ended". */
export function crashWords(why: string | undefined): string {
  const first = (why ?? "").split("\n")[0].trim();
  if (!first || first === "idle" || first === "quit" || first === "ended" || first === "closed") return "";
  const m = /^exit status (-?\d+)$/i.exec(first);
  if (m) return `Kyro stopped unexpectedly (exit status ${m[1]}).`;
  return `Kyro stopped unexpectedly: ${first.replace(/[.:]$/, "")}.`;
}

/** The line under a session that ended: why, in plain words. */
export function endedLine(why: string | undefined, trustDeclined = false): string {
  if (trustDeclined) return "You did not trust this folder, so the session closed. Its conversation is saved.";
  const crash = crashWords(why);
  return crash ? `This session ended: ${crash} Its conversation is saved.` : "This session ended. Its conversation is saved.";
}

/** Two paths name the same folder (Windows: any case, either slash). */
export function sameFolder(a: string | undefined, b: string | undefined): boolean {
  if (!a || !b) return false;
  const n = (p: string) => p.replace(/[\\/]+$/, "").replace(/\\/g, "/").toLowerCase();
  return n(a) === n(b);
}
