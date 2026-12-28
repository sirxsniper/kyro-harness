// What Kyro Cloud's calls made, as the conversation shows it: a song's
// style as tags and its length, a call's picture files, the name a copy is
// saved under, and a history's made files split into what has a picture
// to show and what is only a line.

import type { AudioClipRef, BlobRef, HistoryMedia, ToolCallFields } from "../../lib/contract";

/** A song's style as at most six tags ("male vocals, pop" → two). */
export function styleTags(style: string | undefined): string[] {
  return (style ?? "")
    .split(/[,;]/)
    .map((s) => s.trim())
    .filter(Boolean)
    .slice(0, 6);
}

/** A song's length as m:ss ("" when not known). */
export function songLength(ms: number | undefined): string {
  if (!ms || ms <= 0) return "";
  const s = Math.round(ms / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** A path's last part. */
export function baseName(p: string | undefined): string {
  return (p ?? "").split(/[\\/]/).pop() ?? "";
}

/** The picture files of a call (saved, but its songs'), in the order of its images. */
export function picturePaths(f: Pick<ToolCallFields, "saved" | "audio">): string[] {
  const songs = (f.audio ?? []) as AudioClipRef[];
  return (f.saved ?? []).filter((p) => !songs.some((s) => s.path === p));
}

/** What Save a copy… saves for a call's picture i: an animation's GIF (not its still), else the picture; and its name. */
export function copyOf(f: Pick<ToolCallFields, "saved" | "audio" | "moving">, im: BlobRef, i: number): { blob: string; name: string } {
  const b = f.moving?.[i] ?? im;
  return { blob: b.blob, name: b.name || baseName(picturePaths(f)[i]) || "picture.png" };
}

/** A history's made files: the pictures to show (with a file), and every row (songs, and lines for what is gone or not loaded). */
export function madeParts(list: HistoryMedia[]): { pictures: HistoryMedia[]; rows: HistoryMedia[] } {
  return {
    pictures: list.filter((x) => x.kind === "picture" && !!x.picture && !x.missing && !x.not_loaded),
    rows: list.filter((x) => x.kind === "song" || x.missing || x.not_loaded),
  };
}
