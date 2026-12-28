import { describe, expect, it } from "vitest";
import type { CoreFrame, DesktopPicture, HistoryMedia, ItemFields, ProtocolEvent, ToolCallFields } from "../../lib/contract";
import { mockBackend } from "../../lib/backend/mock";
import { cloudShas, cloudState } from "../../lib/backend/mock/scenarios/cloud";
import { toolLook } from "../../lib/ui";
import { toolLook as panelLook } from "../panel/lib/icons";
import { baseName, copyOf, historyPicture, madeParts, picturePaths, rowPicture, songLength, styleTags, viewerList } from "./media";

describe("Kyro Cloud's media in the conversation", () => {
  it("writes a song's style as tags and its length as m:ss", () => {
    expect(styleTags("male vocals, cinematic pop ballad;  piano ,")).toEqual(["male vocals", "cinematic pop ballad", "piano"]);
    expect(styleTags(undefined)).toEqual([]);
    expect(styleTags("a,b,c,d,e,f,g,h")).toHaveLength(6);
    // a tag said twice (in any case) is one tag: the card's tags are keyed, and a repeat stopped the conversation drawing
    expect(styleTags("pop, upbeat, pop")).toEqual(["pop", "upbeat"]);
    expect(styleTags("Pop; upbeat, POP , pop, rock")).toEqual(["Pop", "upbeat", "rock"]);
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

  it("opens a clicked picture among the session's pictures when the Pictures tab lists it, else alone", () => {
    const at = Date.now() - 86_400_000;
    const listed: DesktopPicture[] = [
      { sha: "a".repeat(64), tool: "screenshot", turn: 1, at },
      { sha: "s".repeat(64), moving: "g".repeat(64), tool: "retouch_picture", turn: 2, at, kind: "made" },
    ];
    expect(viewerList(listed, "s".repeat(64))).toEqual({ pictures: listed, index: 1 });
    expect(viewerList(listed, "g".repeat(64)).index).toBe(1); // by its GIF too
    const alone: DesktopPicture = { sha: "o".repeat(64), tool: "make_picture", turn: 0, at, kind: "made" };
    expect(viewerList(listed, "o".repeat(64), alone)).toEqual({ pictures: [alone], index: 0 });
    expect(viewerList(listed, "o".repeat(64))).toEqual({ pictures: [], index: 0 });

    // a row's picture: its file, the GIF of an animation, the call's tool, turn and time
    const f = { name: "retouch_picture", saved: ["C:\\m\\wink.gif"], moving: [{ blob: "g".repeat(64), name: "wink.gif" }], started_at: at, turn: 3 };
    expect(rowPicture(f, { blob: "s".repeat(64), name: "wink.poster.png", alt: "a wink" }, 0)).toEqual({
      sha: "s".repeat(64),
      moving: "g".repeat(64),
      path: "C:\\m\\wink.gif",
      name: "wink.gif",
      note: "a wink",
      tool: "retouch_picture",
      turn: 3,
      kind: "made",
      at,
    });
    // a history's: when and in which turn the log says, by the tool that made it
    const x: HistoryMedia = { kind: "picture", picture: { blob: "p".repeat(64) }, name: "fox.png", path: "C:\\m\\fox.png", title: "A fox", tool: "make_picture", at, turn: 2 };
    expect(historyPicture(x)).toEqual({ sha: "p".repeat(64), moving: undefined, path: "C:\\m\\fox.png", name: "fox.png", note: "A fox", tool: "make_picture", turn: 2, kind: "made", at });
    expect(historyPicture({ kind: "picture", picture: { blob: "q".repeat(64) }, name: "early.png" })).toMatchObject({ turn: 0, at: 0, tool: "" });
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
    // a style with a tag said twice, a long one, one past the newest 200, one the window cannot play
    expect(f.turns[0].media?.[1].style).toBe("acoustic, calm, acoustic");
    expect(f.turns[1].media?.map((m) => `${m.title}${m.not_loaded ? ":not_loaded" : ""}`)).toEqual(["Rain Room", "First Song:not_loaded", "Static"]);
    expect(f.turns[1].media?.[2].clip?.blob).toBe(cloudShas.broken);
    // each says when and by which tool; the turn's picture is in the Pictures tab, the earlier one is not (past its newest)
    expect(f.turns[0].media?.[0]).toMatchObject({ tool: "make_picture", turn: 1 });
    expect(f.earlier_media?.[0].at).toBeLessThan(Date.now() - 86_400_000);
    const pics = evs.filter((e) => e.type === "state" && e.desktop?.pictures).at(-1);
    const shas = pics?.type === "state" ? pics.desktop!.pictures.map((p) => p.sha) : [];
    expect(shas).toContain(cloudShas.picture);
    expect(shas).not.toContain(cloudShas.earlier);
  });

  it("lists Settings' servers with the Kyro console, signs in from its row (the code box, then Kyro Cloud on) and gives the folder", async () => {
    const { b, evs } = await run("cloud state signed_out");
    const s = (await b.sessions())[0];
    const acks: Record<string, unknown>[] = [];
    b.on("kd:frame", (e) => {
      const f = e.frame as CoreFrame;
      if (f.t === "events") for (const ev of f.events) if (ev.type === "command_ack") acks.push(ev as never);
    });
    const tick = () => new Promise((r) => setTimeout(r, 20));
    const prompt = () => {
      const p = evs.filter((e) => e.type === "item_add" && e.kind === "picker").at(-1);
      return p?.type === "item_add" ? { id: p.id, ...(p.fields as unknown as { title: string; options: { id: string; label: string; description?: string }[] }) } : undefined;
    };
    await b.command(s.id, { type: "desktop.cloud_folder", id: "f0" });
    await tick();
    expect(acks.find((a) => a.command_id === "f0")).toMatchObject({ status: "refused" });
    await b.command(s.id, { type: "desktop.setting", id: "d1", name: "servers" });
    await tick();
    const list = prompt()!;
    expect(list.options.map((o) => o.label)).toEqual(["Kyro", "OpenAI", "Add a server"]);
    expect(list.options[0].description).toMatch(/kyro\.skynest\.uk.*not signed in/);
    await b.command(s.id, { type: "answer", id: "a1", request_id: list.id, option_id: "i0" });
    await tick();
    const acts = prompt()!;
    expect(acts.title).toBe("Kyro");
    await b.command(s.id, { type: "answer", id: "a2", request_id: acts.id, option_id: acts.options.find((o) => /^Sign in with/.test(o.label))!.id });
    await tick();
    expect(prompt()!.title).toMatch(/^Sign in to your Kyro console[\s\S]*ABCD-EFGH/);
    await new Promise((r) => setTimeout(r, 1400));
    const on = evs.filter((e) => e.type === "state" && e.desktop?.cloud).at(-1);
    expect(on?.type === "state" && on.desktop?.cloud?.state).toBe("on");
    await b.command(s.id, { type: "desktop.cloud_folder", id: "f1" });
    await tick();
    expect(acks.find((a) => a.command_id === "f1")).toMatchObject({ status: "accepted", result: { folder: cloudState("on").folder } });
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
