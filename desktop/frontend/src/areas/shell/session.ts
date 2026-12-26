// What a session's row, title and status say about it, from its state parts.

import type { Session } from "../../lib/session/store.svelte";
import { kyroAsks } from "../prompts/logic";

export type Mark = "working" | "needs" | "done" | "ended" | "";

/** The rail's mark: working (spinner), needs you (amber dot), done and not
 * seen yet (check), ended, or nothing (its age shows). */
export function mark(s: Session | undefined): Mark {
  if (!s) return "";
  if (s.info.state === "ended" || s.bye) return "ended";
  const title = s.t.state.desktop?.title?.state;
  if (title === "needs_you" || s.status?.state === "waiting" || kyroAsks(s.prompt)) return "needs";
  if (title === "working" || s.status?.state === "working") return "working";
  if (title === "done") return "done";
  return "";
}

/** Whether a turn runs now (the logo's band, the spinners). */
export function working(s: Session | undefined): boolean {
  return !!s && s.info.state !== "ended" && s.status?.state === "working" && !s.prompt;
}

/** An end the user did not choose, in plain words ("Kyro stopped
 * unexpectedly (exit status 1)."); "" for an end that was asked for: Quit,
 * closed while idle, or the engine closing as it was told (/exit, the trust
 * question answered no), which the window gets as why "ended". */
export function crashWords(why: string | undefined): string {
  const first = (why ?? "").split("\n")[0].trim();
  if (!first || first === "idle" || first === "quit" || first === "ended") return "";
  const m = /^exit status (-?\d+)$/i.exec(first);
  if (m) return `Kyro stopped unexpectedly (exit status ${m[1]}).`;
  return `Kyro stopped unexpectedly: ${first.replace(/[.:]$/, "")}.`;
}

/** The line under a session that ended: why, in plain words. */
export function endedLine(why: string | undefined, trustDeclined = false): string {
  if (trustDeclined) return "You did not trust this folder, so the session closed.";
  const crash = crashWords(why);
  return crash ? `This session ended: ${crash} Its conversation is saved.` : "This session ended. Its conversation is saved.";
}

/** Two paths name the same folder (Windows: any case, either slash). */
export function sameFolder(a: string | undefined, b: string | undefined): boolean {
  if (!a || !b) return false;
  const n = (p: string) => p.replace(/[\\/]+$/, "").replace(/\\/g, "/").toLowerCase();
  return n(a) === n(b);
}
