// What a session's row, title and status say about it, from its state parts.

import type { Session } from "../../lib/session/store.svelte";
import { drawnElsewhere } from "../prompts/held.svelte";

export type Mark = "working" | "needs" | "done" | "ended" | "";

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

/** Whether the session waits on the user: a box Kyro asks (a permission,
 * a question). A picker the window's own dialog answers (Rewind, Fork in
 * the sessions view) is the user's doing on screen, not Kyro needing them. */
export function needsYou(s: Session | undefined): boolean {
  if (!s || s.info.state === "ended") return false;
  const p = s.prompt as { id?: string } | undefined;
  if (p?.id && drawnElsewhere(p.id)) return false;
  return s.t.state.desktop?.title?.state === "needs_you" || s.status?.state === "waiting" || !!s.prompt;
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
