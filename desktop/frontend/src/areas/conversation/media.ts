// What Kyro Cloud's calls made, as the conversation shows it: a song's
// style as tags and its length, a call's picture files, the name a copy is
// saved under, and a history's made files split into what has a picture
// to show and what is only a line.

import type { AudioClipRef, BlobRef, DesktopPicture, HistoryMedia, ToolCallFields } from "../../lib/contract";

/** A song's style as at most six tags ("male vocals, pop" → two), each once (a tag said again, in any case, is left out). */
export function styleTags(style: string | undefined): string[] {
  const seen = new Set<string>();
  return (style ?? "")
    .split(/[,;]/)
    .map((s) => s.trim())
    .filter((s) => {
      const k = s.toLowerCase();
      if (!s || seen.has(k)) return false;
      seen.add(k);
      return true;
    })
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

/** What the viewer opened from the conversation shows: the session's pictures (the Pictures tab's) at the one clicked
 * (its still or an animation's GIF), else that picture alone (one the tab does not list: past its newest, or a
 * history's from before); none when neither is known. */
export function viewerList(listed: DesktopPicture[], blob: string, alone?: DesktopPicture): { pictures: DesktopPicture[]; index: number } {
  const i = listed.findIndex((p) => p.sha === blob || p.moving === blob);
  if (i >= 0) return { pictures: listed, index: i };
  return { pictures: alone ? [alone] : [], index: 0 };
}

/** A made picture of a call's row (picture i of its images), as the viewer shows it on its own. */
export function rowPicture(f: Pick<ToolCallFields, "name" | "saved" | "audio" | "moving" | "started_at"> & { turn?: number }, im: BlobRef, i: number): DesktopPicture {
  const mv = f.moving?.[i];
  return {
    sha: im.blob,
    moving: mv?.blob,
    path: picturePaths(f)[i],
    name: mv?.name || im.name,
    note: im.alt,
    tool: f.name ?? "",
    turn: f.turn ?? 0,
    kind: "made",
    at: f.started_at ?? 0,
  };
}

/** A reopened conversation's made picture (its history), as the viewer shows it on its own. */
export function historyPicture(x: HistoryMedia): DesktopPicture {
  return {
    sha: x.picture?.blob ?? "",
    moving: x.moving?.blob,
    path: x.path,
    name: x.moving?.name || x.name,
    note: x.title || x.name,
    tool: x.tool ?? "",
    turn: x.turn ?? 0,
    kind: "made",
    at: x.at ?? 0,
  };
}
