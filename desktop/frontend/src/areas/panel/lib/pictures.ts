// A picture of the work as the gallery and the viewer name it, and how the
// model reviewed it: its seen:, wrong:, missing: lines (review), or only
// whether it reviewed it and why it is no proof.

import type { DesktopPicture } from "../../../lib/contract";

/** "#3 /settings · 1280×800 · full page", or what the tool said it shows. */
export function caption(p: DesktopPicture): string {
  const head = [p.number ? `#${p.number}` : "", p.place ?? ""].filter(Boolean).join(" ");
  const parts = [head, p.size ?? "", p.full && p.size ? "full page" : ""].filter(Boolean);
  return parts.length ? parts.join(" · ") : p.note || p.tool;
}

export type Review = "seen" | "wrong" | "missing" | "none";

// The whole answers of a wrong: or missing: that name nothing, as Kyro
// reads a review (the engine's noFault and faultNamed): "none", "no",
// "n/a", "nothing", "no …", a dash.
const noFault = new Set(["", "no", "na", "nil", "ok", "okay", "fine", "good", "clean", "correct", "all good", "looks good"]);

/** Whether a wrong: or missing: line names something. */
export function names(line: string | undefined): boolean {
  const say = (line ?? "").toLowerCase().replace(/^[\s*_`;,.:!()[\]\-—–]+|[\s*_`;,.:!()[\]\-—–]+$/g, "");
  if (noFault.has(say)) return false;
  return !/^(none|nothing|n\/a|no |not applicable|not a fault)/.test(say);
}

/** What its review names wrong and missing ("" where it names nothing). */
function faults(p: DesktopPicture): { wrong: string; missing: string } {
  const missing = names(p.review?.missing) ? p.review!.missing : "";
  // Why it is no proof when the review names nothing (covered, cut …).
  const wrong = names(p.review?.wrong) ? p.review!.wrong : p.no_proof && !missing ? p.no_proof : "";
  return { wrong, missing };
}

/** Its review state: wrong (something wrong, so no proof), missing (it lacks a screen), seen, or none yet. */
export function review(p: DesktopPicture): Review {
  const f = faults(p);
  if (f.wrong) return "wrong";
  if (f.missing) return "missing";
  if (p.review?.seen || p.reviewed) return "seen";
  return "none";
}

/** The review's lines, as the model wrote them (Wrong first); a wrong: or missing: that names nothing is left out. */
export function reviewLines(p: DesktopPicture): { kind: "seen" | "wrong" | "missing"; text: string }[] {
  const out: { kind: "seen" | "wrong" | "missing"; text: string }[] = [];
  const f = faults(p);
  if (f.wrong) out.push({ kind: "wrong", text: f.wrong });
  if (f.missing) out.push({ kind: "missing", text: f.missing });
  if (p.review?.seen) out.push({ kind: "seen", text: p.review.seen });
  else if (p.reviewed && !f.wrong && !f.missing) out.push({ kind: "seen", text: p.note || "the model wrote what it saw in it" });
  return out;
}
