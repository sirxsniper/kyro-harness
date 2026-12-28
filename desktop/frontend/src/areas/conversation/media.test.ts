import { describe, expect, it } from "vitest";
import type { CoreFrame, HistoryMedia, ItemFields, ProtocolEvent, ToolCallFields } from "../../lib/contract";
import { mockBackend } from "../../lib/backend/mock";
import { cloudShas, cloudState } from "../../lib/backend/mock/scenarios/cloud";
import { toolLook } from "../../lib/ui";
import { toolLook as panelLook } from "../panel/lib/icons";
import { baseName, copyOf, madeParts, picturePaths, songLength, styleTags } from "./media";

describe("Kyro Cloud's media in the conversation", () => {
  it("writes a song's style as tags and its length as m:ss", () => {
    expect(styleTags("male vocals, cinematic pop ballad;  piano ,")).toEqual(["male vocals", "cinematic pop ballad", "piano"]);
    expect(styleTags(undefined)).toEqual([]);
    expect(styleTags("a,b,c,d,e,f,g,h")).toHaveLength(6);
    expect([songLength(2000), songLength(120_400), songLength(0), songLength(undefined)]).toEqual(["0:02", "2:00", "", ""]);
    expect(baseName("C:\\m\\p\\fox.png")).toBe("fox.png");
    expect(baseName("/m/p/song.mp3")).toBe("song.mp3");
  });

  it("saves an animation's GIF, not its still, and names a picture by its file", () => {
    const anim: Partial<ToolCallFields> = { saved: ["C:\\m\\wink.gif"], moving: [{ blob: "g".repeat(64), name: "wink.gif" }] };
    expect(copyOf(anim, { blob: "s".repeat(64), name: "wink.poster.png" }, 0)).toEqual({ blob: "g".repeat(64), name: "wink.gif" });
    const pic: Partial<ToolCallFields> = { saved: ["C:\\m\\fox.png", "C:\\m\\song.mp3"], audio: [{ clip: { blob: "a".repeat(64) }, mime: "audio/mpeg", path: "C:\\m\\song.mp3" }] };
    expect(picturePaths(pic)).toEqual(["C:\\m\\fox.png"]);
    expect(copyOf(pic, { blob: "p".repeat(64) }, 0)).toEqual({ blob: "p".repeat(64), name: "fox.png" });
  });

  it("shows a history's pictures that have a file, and a line for each song or file gone", () => {
    const list: HistoryMedia[] = [
      { kind: "picture", picture: { blob: "a".repeat(64) }, name: "a.png" },
      { kind: "picture", name: "gone.png", missing: true },
      { kind: "picture", name: "old.png", not_loaded: true },
      { kind: "song", clip: { blob: "b".repeat(64) }, name: "s.mp3" },
    ];
    const p = madeParts(list);
    expect(p.pictures.map((x) => x.name)).toEqual(["a.png"]);
    expect(p.rows.map((x) => x.name)).toEqual(["gone.png", "old.png", "s.mp3"]);
  });

  it("draws Kyro Cloud's tools with the picture and music icons in purple, in both icon sets", () => {
    expect(toolLook("make_picture", "media")).toEqual({ icon: "image", color: "var(--purple)" });
    expect(toolLook("retouch_picture", "media")).toEqual({ icon: "image", color: "var(--purple)" });
    expect(toolLook("make_song", "media")).toEqual({ icon: "music", color: "var(--purple)" });
    expect(toolLook("make_song", "media", "error").icon).toBe("close");
    expect(panelLook("make_picture")).toEqual({ icon: "image", tone: "purple" });
    expect(panelLook("retouch_picture")).toEqual({ icon: "image", tone: "purple" });
    expect(panelLook("make_song")).toEqual({ icon: "music", tone: "purple" });
  });
});

describe("the mock's Kyro Cloud", () => {
  async function run(...texts: string[]) {
    const b = mockBackend({ speed: 0 });
    const evs: ProtocolEvent[] = [];
    b.on("kd:frame", (e) => {
      const f = e.frame as CoreFrame;
      if (f.t === "events") evs.push(...f.events);
    });
    const s = await b.openSession({ folder: "D:\\Projects\\poll-app" });
    await new Promise((r) => setTimeout(r, 5));
    for (const [i, text] of texts.entries()) {
      await b.command(s.id, { type: "send_message", id: "c" + i, text });
      await new Promise((r) => setTimeout(r, 20));
    }
    return { b, evs };
  }
  const calls = (evs: ProtocolEvent[]) => {
    const by = new Map<string, Record<string, unknown>>();
    for (const ev of evs) {
      if (ev.type === "item_add" && ev.kind === "tool_call") by.set(ev.id, { ...ev.fields });
      if (ev.type === "item_update" && by.has(ev.id)) Object.assign(by.get(ev.id)!, ev.fields);
    }
    return [...by.values()] as unknown as ToolCallFields[];
  };

  it("makes a picture, an animation, a song, one being made and one refused", async () => {
    const { evs } = await run("cloud");
    const c = calls(evs);
    expect(c.map((x) => `${x.name}:${x.status}`)).toEqual(["make_picture:done", "retouch_picture:done", "make_song:done", "make_song:running", "make_picture:error"]);
    expect(c.every((x) => x.family === "media")).toBe(true);
    expect(c[0].images?.[0].blob).toBe(cloudShas.picture);
    expect(c[1].images?.[0].blob).toBe(cloudShas.still);
    expect(c[1].moving?.[0]?.blob).toBe(cloudShas.gif);
    expect(c[2].audio?.[0]).toMatchObject({ mime: "audio/wav", title: "Harbour Lights", duration_ms: 2000 });
    expect(c[3].progress).toEqual(["Writing the lyrics…", "Making the song · 0:41"]);
    expect(c[4].reason).toMatch(/^Kyro Cloud is switched off for your account/);
    const pics = evs.filter((e) => e.type === "state" && e.desktop?.pictures).at(-1);
    expect(pics?.type === "state" && pics.desktop!.pictures.filter((p) => p.kind === "made").map((p) => p.moving ?? p.sha)).toEqual([cloudShas.gif, cloudShas.picture]);
  });

  it("has a history with what its calls made, earlier ones first", async () => {
    const { evs } = await run("cloud history");
    const h = evs.find((e) => e.type === "item_add" && e.kind === "history");
    const f = (h?.type === "item_add" ? h.fields : {}) as unknown as ItemFields["history"];
    expect(f.earlier_media?.[0].picture?.blob).toBe(cloudShas.earlier);
    expect(f.turns[0].media?.map((m) => `${m.kind}${m.missing ? ":missing" : ""}`)).toEqual(["picture", "song", "song:missing"]);
  });

  it("says desktop.cloud in every state, and lists Sparky under Kyro Cloud only while on", async () => {
    for (const st of ["on", "off", "off_all", "signed_out", "key_console", "not_set_up", "unreachable", "no_console"] as const) {
      const { evs } = await run("cloud state " + st);
      const last = evs.filter((e) => e.type === "state" && e.desktop?.cloud).at(-1);
      expect(last?.type === "state" && last.desktop?.cloud).toEqual(cloudState(st));
      const model = last?.type === "state" ? last.controls?.find((x) => x.name === "model") : undefined;
      expect(model?.options?.some((o) => o.group === "Kyro Cloud" && o.label === "Sparky")).toBe(st === "on");
    }
    expect(cloudState("on")).toMatchObject({ chat: ["Sparky"], pictures: true, songs: true });
    expect(cloudState("signed_out").line).toMatch(/sign in/);
  });
});
