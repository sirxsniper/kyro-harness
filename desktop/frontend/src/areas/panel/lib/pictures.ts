// A picture of the work as the gallery and the viewer name it, and how the
// model reviewed it: its seen:, wrong:, missing: lines (review), or only
// whether it reviewed it and why it is no proof.

import type { DesktopPicture } from "../../../lib/contract";

/** "#3 /settings · 1280×800", or what the tool said it shows. */
export function caption(p: DesktopPicture): string {
  const head = [p.number ? `#${p.number}` : "", p.place ?? ""].filter(Boolean).join(" ");
  const parts = [head, p.size ?? ""].filter(Boolean);
  return parts.length ? parts.join(" · ") : p.note || p.tool;
}

export type Review = "seen" | "wrong" | "missing" | "none";

/** Its review state: wrong (something wrong, so no proof), missing (it lacks a screen), seen, or none yet. */
export function review(p: DesktopPicture): Review {
  if (p.review?.wrong || p.no_proof) return "wrong";
  if (p.review?.missing) return "missing";
  if (p.review?.seen || p.reviewed) return "seen";
  return "none";
}

/** The review's lines, as the model wrote them (Wrong first). */
export function reviewLines(p: DesktopPicture): { kind: "seen" | "wrong" | "missing"; text: string }[] {
  const out: { kind: "seen" | "wrong" | "missing"; text: string }[] = [];
  const wrong = p.review?.wrong || p.no_proof;
  if (wrong) out.push({ kind: "wrong", text: wrong });
  if (p.review?.missing) out.push({ kind: "missing", text: p.review.missing });
  if (p.review?.seen) out.push({ kind: "seen", text: p.review.seen });
  else if (p.reviewed && !wrong && !p.review?.missing) out.push({ kind: "seen", text: p.note || "the model wrote what it saw in it" });
  return out;
}
