// Kyro Cloud in a mock session: send "cloud" for a turn with what its tools
// make (a picture, a song, an animation as its still, a song still being
// made, a call refused because Kyro Cloud is off), "cloud history" for a
// reopened conversation's history with what its calls made (earlier ones
// too), and "cloud state <on|off|off_all|signed_out|key_console|not_set_up|
// unreachable|no_console>" for the Settings › Models card in each state.
//
// The files are referred to by fixed SHA-256s (cloudShas): the mock has no
// /kd/blob/ route (no production code serves mock files), so viewing the
// mock by hand shows broken thumbnails; the E2E spec (mock-cloud.spec.ts)
// serves them with page.route.

import type { DesktopCloud, DesktopPicture } from "../../../contract";
import type { MockCore, Scenario } from "../core";

/** The fixed SHA-256s of the scenario's files. */
export const cloudShas = {
  picture: "c1".repeat(32),
  still: "c2".repeat(32),
  gif: "c3".repeat(32),
  song: "c4".repeat(32),
  song2: "c5".repeat(32),
  earlier: "c6".repeat(32),
};

const folder = "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop\\media\\poll-app-1a2b3c4d";
const at = (name: string) => folder + "\\" + name;

const lyrics = "[Verse 1]\nLights along the harbour wall\nCounting boats that never call\n\n[Chorus]\nHarbour lights, harbour lights\nKeep me steady through the night";

/** desktop.cloud in each state, as the core says it. */
export function cloudState(state: DesktopCloud["state"]): DesktopCloud {
  switch (state) {
    case "on":
      return { state, console: "Kyro", chat: ["Sparky"], pictures: true, songs: true, folder, licence: "Personal use only (music made with ACE Music)." };
    case "off":
      return { state, console: "Kyro", line: "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on." };
    case "off_all":
      return { state, console: "Kyro", line: "Kyro Cloud is switched off on this console." };
    case "signed_out":
      return { state, console: "Kyro", line: "Kyro Cloud needs your Kyro sign-in on Kyro: sign in with /connect." };
    case "key_console":
      return { state, line: "Kyro Cloud needs your Kyro account sign-in; this server uses a key." };
    case "not_set_up":
      return { state, console: "Kyro", line: "Kyro Cloud is not set up on this console." };
    case "unreachable":
      return { state, console: "Kyro", line: "Kyro Cloud did not answer through Kyro. Try again in a minute." };
  }
  return { state: "no_console" };
}

/** The model picker's Kyro Cloud group while it is on. */
function setCloud(core: MockCore, c: DesktopCloud): void {
  const controls = core.state.controls.map((x) => {
    if (x.name !== "model") return x;
    const options = (x.options ?? []).filter((o) => o.group !== "Kyro Cloud");
    if (c.state === "on") options.push({ value: "Kyro Cloud/Sparky", label: "Sparky", group: "Kyro Cloud", description: "Kyro Cloud · 1M context · sees pictures", meta: "1M · tools · vision" });
    return { ...x, options };
  });
  core.setState({ controls, desktop: { ...core.state.desktop, cloud: c } });
}

function made(sha: string, name: string, tool: string, more: Partial<DesktopPicture> = {}): DesktopPicture {
  return { sha, path: at(name), name, tool, turn: 1, kind: "made", note: name, at: Date.now(), ...more };
}

export const cloudScenario: Scenario = async ({ core, cmd }) => {
  if (cmd.type !== "send_message") return false;
  const text = cmd.text.trim().toLowerCase();
  const st = /^cloud state (\w+)$/.exec(text);
  if (st) {
    core.ack(cmd, { status: "accepted", what: "started" });
    setCloud(core, cloudState(st[1] as DesktopCloud["state"]));
    return true;
  }
  if (text === "cloud history") {
    core.ack(cmd, { status: "accepted", what: "started" });
    core.add("history", {
      earlier: 0,
      earlier_media: [{ kind: "picture", picture: { blob: cloudShas.earlier, name: "2026-12-27-101500-harbour-at-dawn.png" }, name: "2026-12-27-101500-harbour-at-dawn.png", path: at("2026-12-27-101500-harbour-at-dawn.png"), mime: "image/png", width: 1024, height: 1024 }],
      turns: [
        {
          user: "Make a picture of a lighthouse at dusk, then a short song about it.",
          replies: ["Here is the lighthouse, and a 2-second song to go with it."],
          tools: 2,
          media: [
            { kind: "picture", picture: { blob: cloudShas.picture, name: "2026-12-28-153012-lighthouse-at-dusk.png" }, name: "2026-12-28-153012-lighthouse-at-dusk.png", path: at("2026-12-28-153012-lighthouse-at-dusk.png"), mime: "image/png", width: 1024, height: 1024 },
            { kind: "song", clip: { blob: cloudShas.song2, name: "2026-12-28-153512-harbour-lights.wav" }, name: "2026-12-28-153512-harbour-lights.wav", path: at("2026-12-28-153512-harbour-lights.wav"), mime: "audio/wav", title: "Harbour Lights", duration_ms: 2000, style: "acoustic, calm", lyrics },
            { kind: "song", name: "2026-12-20-090000-old.mp3", path: at("2026-12-20-090000-old.mp3"), mime: "audio/mpeg", title: "Gone Song", missing: true },
          ],
        },
      ],
    });
    return true;
  }
  if (text !== "cloud") return false;
  core.ack(cmd, { status: "accepted", what: "started" });
  setCloud(core, cloudState("on"));
  await core.runTurn(cmd.text.trim(), async () => {
    const pic = core.add("tool_call", { name: "make_picture", label: "Picture", icon: "▣", family: "media", status: "running", summary: "a lighthouse at dusk", started_at: Date.now(), progress: ["Waiting for Kyro Cloud's picture maker (1 ahead)"] });
    await core.wait(300);
    const name = "2026-12-28-153012-lighthouse-at-dusk.png";
    core.update(pic, {
      status: "done", progress: null, display: `picture · ${name} · 1024×1024`, duration_ms: 31400, link: at(name), saved: [at(name)],
      images: [{ blob: cloudShas.picture, name, alt: name }],
      result: `Made the picture with Kyro Cloud (Sparky Image, 1024×1024 PNG, 2.1 MB) and saved it to ${at(name)}. The user sees it in the conversation.`,
    });
    const gif = "2026-12-28-153200-lighthouse-keeper.gif";
    core.add("tool_call", {
      name: "retouch_picture", label: "Retouch", icon: "▣", family: "media", status: "done", summary: "animate · wink", display: `animation · ${gif}`, duration_ms: 18000, link: at(gif),
      saved: [at(gif)], images: [{ blob: cloudShas.still, name: gif.replace(/\.gif$/, ".poster.png"), alt: gif }], moving: [{ blob: cloudShas.gif, name: gif }],
      result: `Made the animation with Kyro Cloud and saved it as ${at(gif)} and ${at(gif.replace(/\.gif$/, ".webp"))}.`,
    });
    const song = "2026-12-28-153512-harbour-lights.wav";
    core.add("tool_call", {
      name: "make_song", label: "Song", icon: "♪", family: "media", status: "done", summary: "Harbour Lights", display: `song · ${song} · 0:02`, duration_ms: 64000, link: at(song),
      saved: [at(song)], audio: [{ clip: { blob: cloudShas.song, name: song }, mime: "audio/wav", title: "Harbour Lights", duration_ms: 2000, style: "acoustic, calm, female vocals", lyrics, path: at(song) }],
      result: `Made the song "Harbour Lights" with Kyro Cloud (sparky-music-flash, 0:02 WAV, 31 KB) and saved it to ${at(song)}. Personal use only.`,
    });
    core.add("tool_call", { name: "make_song", label: "Song", icon: "♪", family: "media", status: "running", summary: "Fox Steps", started_at: Date.now(), progress: ["Writing the lyrics…", "Making the song · 0:41"] });
    core.add("tool_call", {
      name: "make_picture", label: "Picture", icon: "▣", family: "media", status: "error", summary: "a red fox", display: "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on.",
      reason: "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on.", duration_ms: 40,
    });
    core.setState({
      desktop: {
        ...core.state.desktop,
        pictures: [made(cloudShas.still, gif, "retouch_picture", { moving: cloudShas.gif, name: gif }), made(cloudShas.picture, name, "make_picture"), ...core.state.desktop.pictures],
      },
    });
    const a = core.add("assistant_message", { text: "", done: false });
    await core.stream(a, "text", "Here is the lighthouse at dusk, its keeper winking, and a short song about the harbour.", 20);
    core.update(a, { done: true });
  });
  return true;
};
