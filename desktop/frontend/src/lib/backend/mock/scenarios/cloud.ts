// Kyro Cloud in a mock session: send "cloud" for a turn with what its tools
// make (a picture, a song, an animation as its still, a song still being
// made, a call refused because Kyro Cloud is off), "cloud history" for a
// reopened conversation's history with what its calls made (earlier ones
// too; a song whose style says a tag twice, one with a long style, one past
// the newest 200, one the window cannot play), and "cloud state <on|off|
// off_all|signed_out|key_console|not_set_up|unreachable|no_console>" for
// the Settings › Models card in each state. Settings' servers are a Kyro
// console ("Kyro", signed in while Kyro Cloud is on) and OpenAI with a key:
// the card's Sign in goes through the console's sign-in (its code box,
// confirmed after a moment: Kyro Cloud is on), and Show folder asks for the
// folder (desktop.cloud_folder).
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
  /** A file the window cannot play (the spec serves text as audio/wav). */
  broken: "c7".repeat(32),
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

/** The mock's servers, as /settings' servers picker lists them: a Kyro console, signed in while Kyro Cloud is on. */
function servers(core: MockCore) {
  const on = core.state.desktop.cloud?.state === "on";
  return [
    { id: "i0", label: "Kyro", description: "https://kyro.skynest.uk/v1 · " + (on ? "signed in as you (member)" : "not signed in") },
    { id: "i1", label: "OpenAI", description: "https://api.openai.com/v1 · key sk-…7f2a" },
    { id: "i2", label: "Add a server", description: "Kyro, a cloud provider, an open-source server or any address" },
  ];
}

// The prompts this scenario opened in each session, and what answering each does.
const opened = new WeakMap<MockCore, Map<string, (option: string) => Promise<void> | void>>();
function mine(core: MockCore): Map<string, (option: string) => Promise<void> | void> {
  let m = opened.get(core);
  if (!m) opened.set(core, (m = new Map()));
  return m;
}

function picker(core: MockCore, title: string, options: { id: string; label: string; description?: string }[], then: (label: string) => Promise<void> | void): string {
  const id = core.add("picker", { title, options, selected: "i0" });
  mine(core).set(id, (o) => then(options.find((x) => x.id === o)?.label ?? ""));
  return id;
}

const signInBox =
  "Sign in to your Kyro console\n\n╭──────────────────────────────────────────╮\n│  Code     ABCD-EFGH                      │\n│  Address  https://kyro.skynest.uk/device │\n╰──────────────────────────────────────────╯\n\nThe page is open in your browser: check the code matches, then confirm it.\n\n⠋ Waiting for you to confirm · the code works for 9 min";

/** The console's device-code sign-in: its box, confirmed after a moment; Kyro Cloud is on then. */
async function signIn(core: MockCore): Promise<void> {
  const id = picker(
    core,
    signInBox,
    [
      { id: "i0", label: "Open the page again", description: "in your browser" },
      { id: "i1", label: "Stop", description: "stop waiting; nothing is saved" },
    ],
    () => undefined,
  );
  await core.wait(1200);
  if ((core.item(id)?.fields as { resolved?: unknown } | undefined)?.resolved) return; // stopped
  mine(core).delete(id);
  core.update(id, { resolved: { by: "cancelled" } });
  setCloud(core, cloudState("on"));
  core.add("notice", { text: "Signed in to Kyro as you (member). Kyro Cloud is on: Sparky, pictures and songs.", level: "ok" });
}

/** Settings' servers row (desktop.setting servers): the list, then a server's actions. */
function serversSetting(core: MockCore): void {
  picker(core, "Servers and keys", servers(core), (label) => {
    if (label !== "Kyro") return;
    picker(
      core,
      "Kyro",
      [
        { id: "i0", label: "Sign in with your Kyro account", description: "Recommended · confirm a code in your browser" },
        { id: "i1", label: "Use an API key", description: "A key from the console's Connect page" },
        { id: "i2", label: "Sign out", description: "on the console too" },
        { id: "i3", label: "Change the address" },
        { id: "i4", label: "Remove this server" },
      ],
      async (action) => {
        if (/^Sign in with/.test(action)) await signIn(core);
        else if (action === "Sign out") {
          setCloud(core, cloudState("signed_out"));
          core.add("notice", { text: "Signed out of Kyro, on the console too.", level: "ok" });
        }
      },
    );
  });
}

export const cloudScenario: Scenario = async ({ core, cmd }) => {
  if (cmd.type === "desktop.setting" && cmd.name === "servers") {
    serversSetting(core);
    core.ack(cmd, { status: "prompt", what: "done", prompt_id: "p" });
    return true;
  }
  if (cmd.type === "answer" && mine(core).has(cmd.request_id)) {
    const then = mine(core).get(cmd.request_id)!;
    mine(core).delete(cmd.request_id);
    core.update(cmd.request_id, {
      resolved: cmd.dismiss ? { by: "remote", command_id: cmd.id, dismissed: true } : { by: "remote", command_id: cmd.id, option_id: cmd.option_id, action: cmd.action },
    });
    core.ack(cmd, { status: "accepted", what: "answered" });
    if (!cmd.dismiss && cmd.option_id) void then(cmd.option_id);
    return true;
  }
  if (cmd.type === "desktop.cloud_folder") {
    const c = core.state.desktop.cloud;
    if (c?.state !== "on" || !c.folder) core.ack(cmd, { status: "refused", what: "refused", message: "Kyro Cloud is not on here, so it has no folder yet." });
    else core.ack(cmd, { status: "accepted", what: "done", result: { folder: c.folder } });
    return true;
  }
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
    const day = 86_400_000;
    const lighthouse = "2026-12-28-153012-lighthouse-at-dusk.png";
    // The earlier picture stands for one the Pictures tab does not list (past its newest 60): the viewer shows it alone.
    core.add("history", {
      earlier: 0,
      earlier_media: [
        {
          kind: "picture", picture: { blob: cloudShas.earlier, name: "2026-12-27-101500-harbour-at-dawn.png" }, name: "2026-12-27-101500-harbour-at-dawn.png",
          path: at("2026-12-27-101500-harbour-at-dawn.png"), mime: "image/png", width: 1024, height: 1024, tool: "make_picture", at: Date.now() - 3 * day,
        },
      ],
      turns: [
        {
          user: "Make a picture of a lighthouse at dusk, then a short song about it.",
          replies: ["Here is the lighthouse, and a 2-second song to go with it."],
          tools: 2,
          media: [
            { kind: "picture", picture: { blob: cloudShas.picture, name: lighthouse }, name: lighthouse, path: at(lighthouse), mime: "image/png", width: 1024, height: 1024, tool: "make_picture", at: Date.now() - 2 * day, turn: 1 },
            // its style says "acoustic" twice: one tag each
            {
              kind: "song", clip: { blob: cloudShas.song2, name: "2026-12-28-153512-harbour-lights.wav" }, name: "2026-12-28-153512-harbour-lights.wav", path: at("2026-12-28-153512-harbour-lights.wav"),
              mime: "audio/wav", title: "Harbour Lights", duration_ms: 2000, style: "acoustic, calm, acoustic", lyrics, tool: "make_song", at: Date.now() - 2 * day, turn: 1,
            },
            { kind: "song", name: "2026-12-20-090000-old.mp3", path: at("2026-12-20-090000-old.mp3"), mime: "audio/mpeg", title: "Gone Song", missing: true, tool: "make_song", turn: 1 },
          ],
        },
        {
          user: "Two more songs, one lofi with rain.",
          replies: ["Here they are; the oldest one is past what the history loads."],
          tools: 3,
          media: [
            {
              kind: "song", clip: { blob: cloudShas.song2, name: "2026-12-28-160000-rain-room.wav" }, name: "2026-12-28-160000-rain-room.wav", path: at("2026-12-28-160000-rain-room.wav"), mime: "audio/wav",
              title: "Rain Room", duration_ms: 2000, style: "dreamy lofi hip hop with soft felt piano and gentle rain in the background", tool: "make_song", turn: 2,
            },
            { kind: "song", name: "2026-11-02-080000-first-song.mp3", path: at("2026-11-02-080000-first-song.mp3"), mime: "audio/mpeg", title: "First Song", not_loaded: true, tool: "make_song", turn: 2 },
            {
              kind: "song", clip: { blob: cloudShas.broken, name: "2026-12-28-161000-static.wav" }, name: "2026-12-28-161000-static.wav", path: at("2026-12-28-161000-static.wav"), mime: "audio/wav",
              title: "Static", duration_ms: 2000, tool: "make_song", turn: 2,
            },
          ],
        },
      ],
    });
    // The turn's picture is in the Pictures tab again, as the core lists a reopened conversation's.
    if (!core.state.desktop.pictures.some((p) => p.sha === cloudShas.picture))
      core.setState({ desktop: { ...core.state.desktop, pictures: [made(cloudShas.picture, lighthouse, "make_picture", { at: Date.now() - 2 * day }), ...core.state.desktop.pictures] } });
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
