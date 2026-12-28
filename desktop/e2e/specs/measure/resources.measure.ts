// The resource probe (docs/desktop/PLAN.md, d): what Kyro Desktop uses, set
// against the budget of ARCHITECTURE.md section 9. It starts the real app on
// the fake model server and measures: the start (window painted, first
// session ready), idle CPU and memory with the window in front and
// minimised, a reply streamed at 1,000 tokens a second (CPU, frames a
// second, the page's script and layout time per frame), the memory each
// more session takes and how fast it starts, idle sessions ended, and the
// sizes of the programs and the frontend. It prints a table and writes it
// as JSON ($KD_MEASURE_JSON, else measure.json in the run folder).
//
// The idle figures come first from the app started on its own, with no
// debugger attached (the tests drive the window over CDP, which costs the
// page some CPU of its own), then from the driven app. Each WebView2
// process is shown by its kind (browser, GPU, renderer, utility), and the
// GPU's own use (its engines' utilisation, Windows' GPU Engine counters)
// beside the CPU.
//
//   KD_MEASURE_IDLE=60       seconds of each idle sample (default 60; 10 with KD_MEASURE_QUICK=1)
//   KD_MEASURE_QUICK=1       shorter samples, no wait for idle sessions to end
//   KD_PACKAGE_DIR=<dir>     where the installer and the portable exe are, for their sizes
//   KD_MEASURE_BASELINE=<f>  an earlier run's JSON: the table shows its figures beside these
//   KD_MEASURE_MEDIA=1       also idle with a conversation open that holds what Kyro Cloud makes (a picture,
//                            an animation and two songs: a reopened conversation's log and files), last

import { test } from "@playwright/test";
import { execFile, execFileSync, spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { appendFileSync, existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";
import { App } from "../../lib/app.ts";
import { wav } from "../cloud/cloud-lib.ts";
import { appDir, appExe, desktopDir, runDir, scratch, sleep, until } from "../../lib/env.ts";
import { FakeModel } from "../../lib/fake.ts";
import { appEnv, makeHome } from "../../lib/home.ts";
import { sample, treeOf, usage, describe, type Proc, type Sample, type TreeUsage } from "../../lib/procs.ts";

const quick = process.env.KD_MEASURE_QUICK === "1";
const idleSeconds = Number(process.env.KD_MEASURE_IDLE) || (quick ? 10 : 60);

interface Row {
  what: string;
  measured: number | null;
  unit: string;
  target: string;
  pass: boolean | null;
  note?: string;
  /** The baseline run's figure for this row (KD_MEASURE_BASELINE). */
  before?: number | null;
}

test("Kyro Desktop's resources against its budget", async ({}, testInfo) => {
  const rows: Row[] = [];
  const add = (what: string, measured: number | null, unit: string, target: number | null, cmp: "<" | "<=" = "<=", note?: string) => {
    const pass = measured === null || target === null ? null : cmp === "<" ? measured < target : measured <= target;
    rows.push({ what, measured: measured === null ? null : Math.round(measured * 100) / 100, unit, target: target === null ? "" : `${cmp} ${target} ${unit}`, pass, note });
  };
  const details: Record<string, unknown> = {};

  const fake = await FakeModel.start({
    models: [{ id: "fake-model", context: 131072, reasoning: true }],
    turns: [{ name: "stream", match: { user: "^stream" }, reply: [{ long: 20000, tps: 1000 }] }],
    default: { reply: [{ text: "ok" }] },
  });
  let app: App | undefined;
  try {
    // 0. Idle with no debugger attached: the app as the user runs it.
    const own = await undriven(fake, idleSeconds);
    details.undriven = own;
    add("Undriven: idle CPU, window in front", own.front.cpuPct, "% of a core", 0.5, "<", kindsNote(own.front));
    add("Undriven: idle CPU, window minimised", own.minimised.cpuPct, "% of a core", 0.2, "<", kindsNote(own.minimised));
    add("Undriven: private memory, one idle session", own.front.privMB, "MB", 320, "<=", memNote(own.front));
    add("Undriven: WebView2 private memory", own.front.webviewMB, "MB", 200);
    add("Undriven: private memory, minimised", own.minimised.privMB, "MB", null, "<=", memNote(own.minimised));
    add("Undriven: GPU engines busy, window in front", own.front.gpuPct ?? null, "%", null);

    // 1. The start: a cold one (a new home), then a warm one in the same home.
    app = await App.launch({ fake, name: "measure", files: { "README.md": "# Measured\n" } });
    const cold = await startTimes(app);
    await app.quit({ keep: true });
    const home = app.home;
    app = await App.launch({ fake, home, name: "measure" });
    const warm = await startTimes(app);
    details.start = { cold, warm };
    add("Window painted, warm start", warm.paint, "ms", 600, "<=", `cold ${Math.round(cold.paint)} ms`);
    add("First session ready after launch, warm", warm.ready, "ms", null, "<=", `cold ${Math.round(cold.ready)} ms`);

    // 2. Idle, the window in front, one idle session.
    await sleep(3000); // the start settles
    const front = await measure(app, idleSeconds);
    details.idleFront = front;
    add("Idle CPU, window in front, one idle session", front.total.cpuPct, "% of a core", 0.5, "<");
    add("Private memory, one idle session: total", front.total.privMB, "MB", 320);
    add("  window (kyro-desktop)", front.byRole.window.privMB, "MB", 60);
    add("  session core", front.byRole.core.privMB, "MB", 80);
    add(`  WebView2 (${front.byRole.webview.count} processes)`, front.byRole.webview.privMB, "MB", 200);

    // 3. Idle, the window minimised.
    await app.call("Window", "minimise");
    await sleep(2000);
    const back = await measure(app, idleSeconds);
    details.idleBackground = back;
    add("Idle CPU, window minimised, sessions idle", back.total.cpuPct, "% of a core", 0.2, "<");
    await app.front();
    await sleep(1500);

    // 4. A reply streamed at 1,000 tokens a second.
    const cdp = await app.page.context().newCDPSession(app.page);
    await cdp.send("Performance.enable");
    const metric = async () => {
      const m = (await cdp.send("Performance.getMetrics")).metrics as { name: string; value: number }[];
      const v = (n: string) => m.find((x) => x.name === n)?.value ?? 0;
      return { script: v("ScriptDuration"), layout: v("LayoutDuration"), style: v("RecalcStyleDuration"), task: v("TaskDuration") };
    };
    const framesBefore = await app.page.evaluate(() => (window as any).__kd?.frames ?? 0);
    const m0 = await metric();
    const t0 = Date.now();
    const streaming = sample(30, 1000);
    const streamingGpu = gpuUse(() => webviewPids(app!), 15);
    await app.sendMessage("stream a long reply");
    await until("the long reply's end", async () => (await app!.fake!.chats()).some((c) => c.turn === "stream" && c.outcome), 90_000, 250);
    const took = (Date.now() - t0) / 1000;
    const framesAfter = await app.page.evaluate(() => (window as any).__kd?.frames ?? 0);
    const m1 = await metric();
    const st = usage((await streaming).filter((s) => s.at <= t0 + took * 1000 + 500), app.pid, app.webviewDir);
    const frames = framesAfter - framesBefore;
    const perFrame = frames > 0 ? ((m1.script - m0.script + m1.layout - m0.layout + m1.style - m0.style) * 1000) / frames : null;
    const streamKinds = kinds((await streaming).filter((s) => s.at <= t0 + took * 1000 + 500), app.pid, app.webviewDir);
    streamKinds.gpuPct = await streamingGpu;
    details.streaming = { seconds: took, frames, metrics: { before: m0, after: m1 }, usage: st, kinds: streamKinds };
    add("Streaming 1,000 tok/s: CPU, all processes", st.total.cpuPct, "% of a core", 10, "<", `window ${st.byRole.window.cpuPct.toFixed(1)} %, core ${st.byRole.core.cpuPct.toFixed(1)} %, WebView2 ${st.byRole.webview.cpuPct.toFixed(1)} %`);
    add("Streaming: WebView2 CPU by kind", streamKinds.webviewCpuPct, "% of a core", null, "<=", kindsNote(streamKinds));
    add("Streaming: GPU engines busy (WebView2)", streamKinds.gpuPct ?? null, "%", null);
    add("Streaming: frames a second", frames / took, "frames/s", 30);
    add("Streaming: script + layout + style per frame", perFrame, "ms", 8, "<");
    await app.screenshot("measure-streamed");

    // 5. More sessions: their start and the memory each takes.
    const one = await measure(app, 8);
    const projects = [join(app.home.root, "project-2"), join(app.home.root, "project-3")];
    const trusted = JSON.parse(readFileSync(join(app.home.dir, "trusted.json"), "utf8"));
    for (const p of projects) {
      mkdirSync(p, { recursive: true });
      trusted[p] = new Date().toISOString();
    }
    writeFileSync(join(app.home.dir, "trusted.json"), JSON.stringify(trusted, null, 2));
    const opens: number[] = [];
    for (const folder of projects) {
      const t = Date.now();
      const info = await app.call("OpenSession", { folder });
      await until("the session ready", async () => (await app!.sessions()).find((s) => s.id === info.id && s.state === "ready"), 30_000, 10);
      opens.push(Date.now() - t);
    }
    await sleep(3000);
    const three = await measure(app, 8);
    const perSession = (three.total.privMB - one.total.privMB) / projects.length;
    details.sessions = { opens, one, three };
    add("Each more idle session: private memory", perSession, "MB", 80);
    add("A session ready after OpenSession (hello)", Math.max(...opens), "ms", 300, "<=", opens.map((o) => `${o} ms`).join(", "));

    // 6. Idle sessions nobody looks at end after idleSessionMinutes.
    if (!quick) {
      await app.call("SetPrefs", { idleSessionMinutes: 1 });
      const before = (await app.sessions()).length;
      await sleep(80_000);
      const after = (await app.sessions()).length;
      details.idleEnd = { before, after };
      add("Unseen idle sessions ended after 1 minute", before - after, "sessions", null, "<=", after < before ? "ended" : "none ended (idleSessionMinutes not working yet)");
      rows[rows.length - 1].pass = after < before;
    }

    // 6b. Idle with a conversation open that holds what Kyro Cloud makes:
    // a picture, an animation and two songs (a reopened conversation: its
    // log's media events and their files). The animation shows as its
    // still and the songs are played from the window's cache, never held
    // in memory: nothing should move or grow.
    if (process.env.KD_MEASURE_MEDIA === "1") {
      await app.quit().catch(() => undefined); // its home goes with the run folder
      app = undefined;
      app = await withMedia(fake);
      await app.front();
      await sleep(4000);
      const media = await measure(app, idleSeconds);
      details.idleMedia = media;
      const shown = await app.page.evaluate(() => ({
        pictures: [...document.querySelectorAll("[data-kind=history] img")].filter((i) => (i as HTMLImageElement).naturalWidth > 0).length,
        players: document.querySelectorAll("[data-kind=history] audio").length,
        moving: document.getAnimations().filter((a) => a.playState === "running").length,
      }));
      details.idleMediaShown = shown;
      const what = `${shown.pictures} pictures and ${shown.players} players shown, ${shown.moving} animations running`;
      add("Idle CPU, a conversation with a picture, an animation and two songs", media.total.cpuPct, "% of a core", 0.5, "<", what);
      add("Private memory, that conversation open: total", media.total.privMB, "MB", 320, "<=",
        `window ${media.byRole.window.privMB.toFixed(0)} MB, core ${media.byRole.core.privMB.toFixed(0)} MB, WebView2 ${media.byRole.webview.privMB.toFixed(0)} MB`);
      add("  its session core", media.byRole.core.privMB, "MB", 80);
      add("  its WebView2", media.byRole.webview.privMB, "MB", 200);
      await app.screenshot("measure-media");
    }
  } finally {
    // The figures are taken: a file WebView2 still holds a moment longer leaves the folder for the script to remove.
    await app?.quit().catch((e) => console.log(`the run's home is left: ${e instanceof Error ? e.message : e}`));
    await fake.stop();
  }

  // 7. Sizes.
  const size = (p: string) => (existsSync(p) ? statSync(p).size / (1024 * 1024) : null);
  add("Download: kyro-desktop.exe", size(join(appDir(), "kyro-desktop.exe")), "MB", 10.5);
  add("Download: kyro-desktop-core.exe", size(join(appDir(), "kyro-desktop-core.exe")), "MB", 40);
  const pkg = process.env.KD_PACKAGE_DIR;
  if (pkg && existsSync(pkg)) {
    for (const f of readdirSync(pkg)) {
      if (/Setup.*\.exe$/i.test(f)) add(`Download: ${f}`, size(join(pkg, f)), "MB", 22);
      if (/portable.*\.exe$/i.test(f)) add(`Download: ${f}`, size(join(pkg, f)), "MB", null);
    }
  } else {
    rows.push({ what: "Download: installer", measured: null, unit: "MB", target: "<= 22 MB", pass: null, note: "not built (scripts/package.ps1, then KD_PACKAGE_DIR)" });
  }
  const assets = join(desktopDir, "frontend", "dist", "assets");
  if (existsSync(assets)) {
    let gz = 0;
    for (const f of readdirSync(assets)) if (/\.(js|css)$/.test(f)) gz += gzipSync(readFileSync(join(assets, f))).length;
    add("Frontend bundle (all of dist/assets, gzip)", gz / 1024, "KB", 250);
  }

  const base = process.env.KD_MEASURE_BASELINE;
  if (base && existsSync(base)) {
    const old = (JSON.parse(readFileSync(base, "utf8")).rows ?? []) as Row[];
    for (const r of rows) {
      const o = old.find((x) => x.what === r.what);
      if (o) r.before = o.measured;
    }
  }
  const table = format(rows);
  console.log("\n" + table + "\n");
  const out = process.env.KD_MEASURE_JSON || join(runDir(), "measure.json");
  writeFileSync(out, JSON.stringify({ at: new Date().toISOString(), rows, details }, null, 2));
  console.log("written: " + out);
  await testInfo.attach("measure.txt", { body: table, contentType: "text/plain" });
});

/**
 * The app started again on a conversation that holds what Kyro Cloud makes:
 * a turn of the session's own is written to its log, then the app quits,
 * the log gets four calls (a picture, an animation, two songs of 90 s, about
 * the size of real ones) with their media events and the files in the
 * home's media folder, and the app, started again in the same home, reopens
 * it (On start: reopen; else opened by its path, or chosen in the sessions
 * rail, as a user would). It returns once the core has copied the files into
 * the window's cache and the history is in view. A home of its own.
 */
async function withMedia(fake: FakeModel): Promise<App> {
  const app = await App.launch({ fake, name: "measure-media", files: { "README.md": "# Measured\n" } });
  const id = (await app.sessions())[0].id;
  await app.sendMessage("hello, a conversation to hold pictures and songs");
  await until("its reply", async () => (await app.transcript(id)).items.some((it) => it.kind === "turn_end"), 30_000, 200);
  const conv = String((await app.sessions()).find((s) => s.id === id)?.conversation || (await app.transcript(id)).state.desktop?.conversation || "");
  if (!conv.endsWith(".jsonl") || !existsSync(conv)) throw new Error(`no conversation to hold the media (${conv})`);
  const home = app.home;
  await app.quit({ keep: true });
  const fixtures = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "fixtures");
  const media = join(home.dir, "media", "measured");
  mkdirSync(media, { recursive: true });
  const put = (name: string, data: Buffer) => {
    writeFileSync(join(media, name), data);
    return { path: join(media, name), sha256: createHash("sha256").update(data).digest("hex"), bytes: data.length };
  };
  const pic = put("2026-12-28-153012-lighthouse-at-dusk.png", readFileSync(join(fixtures, "picture.png")));
  const gif = put("2026-12-28-153200-lighthouse-keeper.gif", readFileSync(join(fixtures, "moving.gif")));
  const still = put("2026-12-28-153200-lighthouse-keeper.poster.png", readFileSync(join(fixtures, "still.png")));
  const song1 = put("2026-12-28-153512-harbour-lights.wav", wav(90, 16000, 330));
  const song2 = put("2026-12-28-154012-fox-steps.wav", wav(90, 16000, 440));
  const t = new Date().toISOString();
  const call = (cid: string, name: string) => ({ id: cid, type: "function", function: { name, arguments: "{}" } });
  const lines: unknown[] = [
    { t, kind: "message", msg: { role: "user", content: "Make a picture of a lighthouse at dusk, animate its keeper, and two songs about the harbour." } },
    { t, kind: "message", msg: { role: "assistant", content: "", tool_calls: [call("m1", "make_picture"), call("m2", "retouch_picture"), call("m3", "make_song"), call("m4", "make_song")] } },
    { t, kind: "media", data: { id: "m1", tool: "make_picture", items: [{ kind: "image", mime: "image/png", w: 512, h: 320, ...pic }] } },
    { t, kind: "media", data: { id: "m2", tool: "retouch_picture", items: [{ kind: "image", mime: "image/gif", w: 160, h: 160, ...gif, poster_sha256: still.sha256 }] } },
    { t, kind: "media", data: { id: "m3", tool: "make_song", items: [{ kind: "audio", mime: "audio/wav", seconds: 90, title: "Harbour Lights", style: "acoustic, calm", lyrics: "[Verse]\nLights on the water", ...song1 }] } },
    { t, kind: "media", data: { id: "m4", tool: "make_song", items: [{ kind: "audio", mime: "audio/wav", seconds: 90, title: "Fox Steps", style: "folk", lyrics: "[Verse]\nSoft steps in the snow", ...song2 }] } },
    ...["m1", "m2", "m3", "m4"].map((cid) => ({ t, kind: "message", msg: { role: "tool", tool_call_id: cid, content: "Made it with Kyro Cloud." } })),
    { t, kind: "message", msg: { role: "assistant", content: "Here they are: the lighthouse, its keeper winking, and two songs." } },
  ];
  appendFileSync(conv, lines.map((l) => JSON.stringify(l)).join("\n") + "\n");

  const again = await App.launch({ fake, home, name: "measure-media", folder: false });
  const same = (a: string) => a.replace(/\//g, "\\").toLowerCase() === conv.replace(/\//g, "\\").toLowerCase();
  // The window's start reopens the project's newest conversation (On start: reopen); otherwise it is asked for by its path.
  const s = await until("the window's start", async () => (await again.sessions()).find((x) => x.state === "ready"), 30_000, 200).catch(() => undefined);
  if (!s || !same(s.conversation)) {
    const opened = await again.call("OpenSession", { folder: home.project, conversation: conv });
    await until("the reopened session", async () => (await again.sessions()).find((x) => x.id === opened.id && x.state === "ready"), 60_000, 200);
    // the new conversation the start opened is closed: one session core is measured
    if (s && s.id !== opened.id) await again.call("CloseSession", s.id, true).catch(() => undefined);
  }
  const hist = again.page.locator("[data-kind=history]").last();
  // Before the window has read the project's list it shows a new conversation: then it is chosen in the sessions rail.
  if (!(await hist.waitFor({ state: "visible", timeout: 10_000 }).then(() => true, () => false))) {
    await again.page.getByRole("navigation", { name: "Projects and sessions" }).getByRole("button", { name: /^hello, a conversation to hold/ }).first().click();
  }
  await hist.waitFor({ state: "visible", timeout: 60_000 });
  // The core copies the files into the window's cache (their SHA-256 checked as it copies): measured once it is done.
  const cache = join(home.dir, "cache", "blobs");
  await until("the files in the window's cache", async () => [pic, gif, still, song1, song2].every((f) => existsSync(join(cache, f.sha256))), 60_000, 250);
  await hist.scrollIntoViewIfNeeded();
  return again;
}

/** The start's times, from the process's launch: the page's first paint and the first session ready. */
async function startTimes(app: App): Promise<{ paint: number; ready: number; cdp: number }> {
  const ready = Date.now() - app.launchedAt; // App.launch waits for the session
  const t = await app.page.evaluate(() => {
    const p = performance.getEntriesByType("paint").find((e) => e.name === "first-contentful-paint") ?? performance.getEntriesByType("paint")[0];
    return { origin: performance.timeOrigin, paint: p ? p.startTime : performance.now() };
  });
  return { paint: t.origin + t.paint - app.launchedAt, ready, cdp: 0 };
}

async function measure(app: App, seconds: number): Promise<TreeUsage> {
  const u = usage(await sample(seconds, 1000), app.pid, app.webviewDir);
  console.log(describe(u));
  return u;
}

function format(rows: Row[]): string {
  const w = Math.max(...rows.map((r) => r.what.length), 10);
  const withBefore = rows.some((r) => r.before !== undefined);
  const fig = (v: number | null | undefined, unit: string) => (v === null || v === undefined ? "-" : `${v} ${unit}`);
  const head = `${"What".padEnd(w)}  ${withBefore ? "Before".padStart(20) + "  " : ""}${"Measured".padStart(20)}  ${"Target".padEnd(22)}  Result`;
  const lines = [head, "-".repeat(head.length + 10)];
  for (const r of rows) {
    const res = r.pass === null ? "" : r.pass ? "pass" : "FAIL";
    const before = withBefore ? fig(r.before, r.unit).padStart(20) + "  " : "";
    lines.push(`${r.what.padEnd(w)}  ${before}${fig(r.measured, r.unit).padStart(20)}  ${r.target.padEnd(22)}  ${res}${r.note ? "  (" + r.note + ")" : ""}`);
  }
  return lines.join("\n");
}

/** A process's kind: the window, a core, or WebView2's browser, gpu, renderer, utility (its --type). */
function kindOf(p: Proc): string {
  if (p.name === "kyro-desktop.exe") return "window";
  if (p.name === "kyro-desktop-core.exe") return "core";
  const m = /--type=([\w-]+)/.exec(p.cmd);
  if (!m) return "browser";
  return m[1] === "gpu-process" ? "gpu" : m[1] === "crashpad-handler" ? "crashpad" : m[1];
}

interface KindUsage {
  seconds: number;
  /** Per kind: the most processes seen at once, mean private MB, CPU % of one core. */
  kinds: Record<string, { count: number; privMB: number; cpuPct: number }>;
  privMB: number;
  webviewMB: number;
  cpuPct: number;
  webviewCpuPct: number;
  /** The GPU engines' utilisation for WebView2's processes (null: not read). */
  gpuPct?: number | null;
}

/** What the app's processes used over samples, by kind. */
function kinds(samples: Sample[], rootPid: number, webviewDir: string): KindUsage {
  const out: KindUsage = { seconds: 0, kinds: {}, privMB: 0, webviewMB: 0, cpuPct: 0, webviewCpuPct: 0 };
  if (samples.length < 2) return out;
  const trees = samples.map((s) => treeOf(s, rootPid, webviewDir));
  const cpuMs: Record<string, number> = {};
  trees.forEach((t, i) => {
    const per: Record<string, { n: number; priv: number }> = {};
    for (const p of t) {
      const k = kindOf(p);
      per[k] ??= { n: 0, priv: 0 };
      per[k].n++;
      per[k].priv += p.priv / (1024 * 1024);
    }
    for (const [k, v] of Object.entries(per)) {
      out.kinds[k] ??= { count: 0, privMB: 0, cpuPct: 0 };
      out.kinds[k].count = Math.max(out.kinds[k].count, v.n);
      out.kinds[k].privMB += v.priv / trees.length;
    }
    if (i === 0) return;
    const before = new Map(trees[i - 1].map((p) => [p.pid, p]));
    for (const p of t) {
      const b = before.get(p.pid);
      if (b && p.cpu >= b.cpu) cpuMs[kindOf(p)] = (cpuMs[kindOf(p)] ?? 0) + (p.cpu - b.cpu) / 10_000;
    }
  });
  out.seconds = (samples[samples.length - 1].at - samples[0].at) / 1000;
  for (const [k, v] of Object.entries(out.kinds)) {
    v.cpuPct = out.seconds > 0 ? ((cpuMs[k] ?? 0) / (out.seconds * 1000)) * 100 : 0;
    out.privMB += v.privMB;
    out.cpuPct += v.cpuPct;
    if (k !== "window" && k !== "core") {
      out.webviewMB += v.privMB;
      out.webviewCpuPct += v.cpuPct;
    }
  }
  return out;
}

const kindsNote = (u: KindUsage) =>
  Object.entries(u.kinds)
    .filter(([, v]) => v.cpuPct >= 0.005)
    .map(([k, v]) => `${k} ${v.cpuPct.toFixed(2)} %`)
    .join(", ");
const memNote = (u: KindUsage) =>
  Object.entries(u.kinds)
    .map(([k, v]) => `${k} ${v.privMB.toFixed(0)}`)
    .join(", ") + " MB";

/** The pids of an app's WebView2 processes now. */
async function webviewPids(app: App): Promise<number[]> {
  const s = await sample(0);
  return s.length ? treeOf(s[0], app.pid, app.webviewDir).filter((p) => p.name === "msedgewebview2.exe").map((p) => p.pid) : [];
}

/**
 * How busy the GPU is for these processes over seconds: the sum of their
 * GPU engines' utilisation (Windows' "GPU Engine" counters, 100 = one
 * engine busy all the time), the mean of one-second samples. null when the
 * counters cannot be read.
 */
async function gpuUse(pids: () => Promise<number[]>, seconds: number): Promise<number | null> {
  const ids = await pids();
  if (!ids.length) return null;
  const counters = ids.map((id) => `'\\GPU Engine(pid_${id}_*)\\Utilization Percentage'`).join(",");
  const script = [
    "$ErrorActionPreference = 'SilentlyContinue'",
    `$r = Get-Counter -Counter @(${counters}) -SampleInterval 1 -MaxSamples ${Math.max(1, Math.round(seconds))}`,
    "if (-not $r) { 'none'; exit }",
    "($r | ForEach-Object { ($_.CounterSamples | Measure-Object CookedValue -Sum).Sum } | Measure-Object -Average).Average",
  ].join("\n");
  return await new Promise((resolve) => {
    execFile("powershell.exe", ["-NoProfile", "-NonInteractive", "-Command", script], { windowsHide: true, timeout: (seconds + 30) * 1000 }, (err, out) => {
      const v = Number(String(out).trim().split(/\r?\n/).pop());
      resolve(err || !Number.isFinite(v) ? null : Math.round(v * 100) / 100);
    });
  });
}

/**
 * The app as the user runs it: started on a throwaway home with no
 * debugging port, idle in front, then minimised (as Windows' own minimise
 * does it), each for seconds.
 */
async function undriven(fake: FakeModel, seconds: number): Promise<{ front: KindUsage; minimised: KindUsage }> {
  const home = makeHome(scratch("undriven-"), { server: fake.url, model: "fake-model", files: { "README.md": "# Measured\n" } });
  const exe = appExe();
  const proc = spawn(exe, [home.project], { cwd: home.root, env: appEnv(home), stdio: "ignore" });
  const wv = join(home.dir, "desktop", "webview");
  const show = (cmd: number) =>
    execFileSync(
      "powershell.exe",
      [
        "-NoProfile",
        "-NonInteractive",
        "-Command",
        `Add-Type -Name W -Namespace KdMeasure -MemberDefinition '[DllImport("user32.dll")] public static extern bool ShowWindow(System.IntPtr h, int c);'; $h = (Get-Process -Id ${proc.pid}).MainWindowHandle; [void][KdMeasure.W]::ShowWindow($h, ${cmd})`,
      ],
      { windowsHide: true },
    );
  const pids = async () => {
    const s = await sample(0);
    return s.length ? treeOf(s[0], proc.pid!, wv).filter((p) => p.name === "msedgewebview2.exe").map((p) => p.pid) : [];
  };
  try {
    await sleep(15_000); // the opening and the session's start settle
    const gpuFront = gpuUse(pids, Math.min(seconds, 20));
    const front = kinds(await sample(seconds, 1000), proc.pid!, wv);
    front.gpuPct = await gpuFront;
    console.log("undriven, in front: " + JSON.stringify(front));
    show(6); // SW_MINIMIZE
    await sleep(3000);
    const minimised = kinds(await sample(seconds, 1000), proc.pid!, wv);
    console.log("undriven, minimised: " + JSON.stringify(minimised));
    show(9); // SW_RESTORE
    return { front, minimised };
  } finally {
    const exited = new Promise<void>((r) => proc.once("exit", () => r()));
    spawnSync(exe, ["--quit"], { env: appEnv(home), timeout: 15_000, windowsHide: true });
    await Promise.race([exited, sleep(15_000)]);
    if (proc.exitCode === null) spawnSync("taskkill", ["/PID", String(proc.pid), "/T", "/F"], { windowsHide: true });
  }
}
