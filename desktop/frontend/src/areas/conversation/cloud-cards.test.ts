// Kyro Cloud's cards as they draw (SPEC 7.3's unit line: SongCard, ToolRow
// media, Line history media), rendered on the server side (svelte/server):
// what each state says and which buttons it has. What only a running page
// does (a player that fails, a click) is the mock spec's
// (e2e/specs/cloud/mock-cloud.spec.ts).

import { describe, expect, it, vi } from "vitest";
import { render } from "svelte/server";
import type { HistoryMedia, Item } from "../../lib/contract";
import { setApp, type App } from "../shell/app.svelte";
import Line from "./Line.svelte";
import SongCard from "./SongCard.svelte";
import ToolRow from "./ToolRow.svelte";

// The backend module reads the page's address and window when loaded: a plain page's (the mock), with no query.
vi.hoisted(() => {
  const g = globalThis as { location?: unknown; window?: unknown };
  g.location ??= { search: "", href: "http://127.0.0.1/", origin: "http://127.0.0.1", hostname: "127.0.0.1" };
  g.window ??= globalThis;
});

// The window's state as the cards read it (its prefs); nothing is clicked here.
const app = { prefs: { pictures: true, pictureSize: "medium" }, ui: {}, thinkingOpen: false, width: 1440 } as unknown as App;
try {
  setApp(app); // outside a component its context cannot be set: the app is kept all the same
} catch {
  /* expected */
}

const sha = (c: string) => c.repeat(64);
const html = (body: string) => body.replace(/<!--[^>]*-->/g, "");

describe("SongCard", () => {
  it("draws a song with its title, length, each style tag once, its player, Save a copy…, Show in folder and Lyrics", () => {
    const { body } = render(SongCard, {
      props: { clip: { blob: sha("a") }, mime: "audio/wav", title: "Harbour Lights", style: "pop, upbeat, pop, Upbeat", lyrics: "[Verse]", path: "C:\\m\\song.wav", durationMs: 2000 },
    });
    const b = html(body);
    expect(b).toContain("Harbour Lights");
    expect(b).toContain("0:02");
    expect(b.match(/class="tagtext[^"]*">([^<]*)</g)?.map((x) => x.replace(/.*>/, "").replace(/<$/, ""))).toEqual(["pop", "upbeat"]);
    expect(b).toMatch(/<audio[^>]*preload="metadata"[^>]*src="\/kd\/blob\/a{64}\?type=audio%2Fwav"/);
    expect(b).toContain("Save a copy…");
    expect(b).toContain("Show in folder");
    expect(b).toContain("Lyrics");
    expect(b).toContain("Personal use only · made with Kyro Cloud");
  });

  it("waits to read a history's song until it is in view (preload none first)", () => {
    const { body } = render(SongCard, { props: { compact: true, clip: { blob: sha("a") }, mime: "audio/wav", title: "Old", durationMs: 2000 } });
    expect(body).toMatch(/<audio[^>]*preload="none"/);
  });

  it("says a song gone, and names an older one with Open file, with no player", () => {
    const gone = html(render(SongCard, { props: { compact: true, title: "Gone Song", path: "C:\\m\\old.mp3", missing: true } }).body);
    expect(gone).toContain("The song file is no longer at C:\\m\\old.mp3.");
    expect(gone).not.toContain("<audio");
    const old = html(render(SongCard, { props: { compact: true, title: "First Song", path: "C:\\m\\first.mp3", notLoaded: true } }).body);
    expect(old).toMatch(/Older song: <button[^>]*>Open file<\/button>/);
    expect(old).not.toContain("<audio");
  });
});

describe("ToolRow media", () => {
  const row = (fields: Record<string, unknown>): Item => ({ id: "t1", kind: "tool_call", fields: { status: "done", family: "media", ...fields } as never });

  it("shows a made picture with Open, Save a copy… and Show in folder; an animation as its still with its badge", () => {
    const pic = html(render(ToolRow, { props: { session: "s1", item: row({ name: "make_picture", label: "Picture", images: [{ blob: sha("b"), name: "fox.png", alt: "a fox" }], saved: ["C:\\m\\fox.png"], link: "C:\\m\\fox.png" }) } }).body);
    expect(pic).toMatch(/<img[^>]*src="\/kd\/blob\/b{64}"[^>]*alt="a fox"/);
    for (const b of ["Open", "Save a copy…", "Show in folder"]) expect(pic).toContain(b);
    const anim = html(
      render(ToolRow, {
        props: { session: "s1", item: row({ name: "retouch_picture", label: "Retouch", images: [{ blob: sha("c"), name: "wink.poster.png" }], moving: [{ blob: sha("d"), name: "wink.gif" }], saved: ["C:\\m\\wink.gif"] }) },
      }).body,
    );
    expect(anim).toMatch(/src="\/kd\/blob\/c{64}"/);
    expect(anim).not.toContain(sha("d")); // the GIF plays in the viewer only
    expect(anim).toContain("▶ moving");
  });

  it("plays a made song in its card", () => {
    const song = html(
      render(ToolRow, {
        props: { session: "s1", item: row({ name: "make_song", label: "Song", audio: [{ clip: { blob: sha("e") }, mime: "audio/mpeg", title: "Fox Steps", duration_ms: 61000, style: "folk", path: "C:\\m\\fox.mp3" }], saved: ["C:\\m\\fox.mp3"] }) },
      }).body,
    );
    expect(song).toContain('data-kind="song"');
    expect(song).toContain("Fox Steps");
    expect(song).toContain("1:01");
    expect(song).toMatch(/<audio[^>]*preload="metadata"[^>]*src="\/kd\/blob\/e{64}\?type=audio%2Fmpeg"/);
  });
});

describe("Line history media", () => {
  const history = (turns: unknown[], earlier?: HistoryMedia[]): Item => ({ id: "h1", kind: "history", fields: { turns, earlier: 0, earlier_media: earlier } as never });
  const session = { id: "s1", info: { folder: "C:\\p" }, t: { state: {}, items: [] } } as never;

  it("shows earlier media first, then each turn's pictures, songs and lines for files gone or not loaded", () => {
    const b = html(
      render(Line, {
        props: {
          session,
          item: history(
            [
              {
                user: "draw and sing",
                replies: ["Done."],
                tools: 2,
                media: [
                  { kind: "picture", picture: { blob: sha("f") }, moving: { blob: sha("g") }, name: "wink.gif" },
                  { kind: "song", clip: { blob: sha("h") }, name: "s.wav", mime: "audio/wav", title: "Tune", duration_ms: 2000 },
                  { kind: "picture", name: "gone.png", path: "C:\\m\\gone.png", missing: true },
                  { kind: "picture", name: "old.png", path: "C:\\m\\old.png", not_loaded: true },
                ],
              },
            ],
            [{ kind: "picture", picture: { blob: sha("i") }, name: "early.png" }],
          ),
        },
      }).body,
    );
    expect(b.indexOf("Earlier in this conversation")).toBeGreaterThan(-1);
    expect(b.indexOf(sha("i"))).toBeLessThan(b.indexOf("draw and sing"));
    expect(b).toMatch(/<img src="\/kd\/blob\/f{64}"/);
    expect(b).toContain("▶ moving");
    expect(b).not.toContain(sha("g"));
    expect(b).toMatch(/<audio[^>]*preload="none"[^>]*src="\/kd\/blob\/h{64}\?type=audio%2Fwav"/);
    expect(b).toContain("The picture file is no longer at C:\\m\\gone.png.");
    expect(b).toMatch(/Older picture: <button[^>]*>old.png<\/button>/);
  });
});
