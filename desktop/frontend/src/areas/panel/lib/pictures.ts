// A picture of the work as the gallery and the viewer name it.

import type { DesktopPicture } from "../../../lib/contract";

/** "#3 · /settings · 1280×800", or what the tool said it shows. */
export function caption(p: DesktopPicture): string {
  const head = [p.number ? `#${p.number}` : "", p.place ?? ""].filter(Boolean).join(" ");
  const parts = [head, p.size ?? ""].filter(Boolean);
  return parts.length ? parts.join(" · ") : p.note || p.tool;
}

/** How the model reviewed it: seen (it wrote what it saw), wrong (no proof, and why), or none. */
export function review(p: DesktopPicture): "seen" | "wrong" | "none" {
  if (p.no_proof) return "wrong";
  if (p.reviewed) return "seen";
  return "none";
}
