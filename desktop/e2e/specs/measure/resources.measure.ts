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
//   KD_MEASURE_IDLE=60     seconds of each idle sample (default 60; 10 with KD_MEASURE_QUICK=1)
//   KD_MEASURE_QUICK=1     shorter samples, no wait for idle sessions to end
//   KD_PACKAGE_DIR=<dir>   where the installer and the portable exe are, for their sizes

import { test } from "@playwright/test";
import { existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { gzipSync } from "node:zlib";
import { App } from "../../lib/app.ts";
import { appDir, desktopDir, runDir, sleep, until } from "../../lib/env.ts";
import { FakeModel } from "../../lib/fake.ts";
import { sample, usage, describe, type TreeUsage } from "../../lib/procs.ts";

const quick = process.env.KD_MEASURE_QUICK === "1";
const idleSeconds = Number(process.env.KD_MEASURE_IDLE) || (quick ? 10 : 60);

interface Row {
  what: string;
  measured: number | null;
  unit: string;
  target: string;
  pass: boolean | null;
  note?: string;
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
    await app.sendMessage("stream a long reply");
    await until("the long reply's end", async () => (await app!.fake!.chats()).some((c) => c.turn === "stream" && c.outcome), 90_000, 250);
    const took = (Date.now() - t0) / 1000;
    const framesAfter = await app.page.evaluate(() => (window as any).__kd?.frames ?? 0);
    const m1 = await metric();
    const st = usage((await streaming).filter((s) => s.at <= t0 + took * 1000 + 500), app.pid, app.webviewDir);
    const frames = framesAfter - framesBefore;
    const perFrame = frames > 0 ? ((m1.script - m0.script + m1.layout - m0.layout + m1.style - m0.style) * 1000) / frames : null;
    details.streaming = { seconds: took, frames, metrics: { before: m0, after: m1 }, usage: st };
    add("Streaming 1,000 tok/s: CPU, all processes", st.total.cpuPct, "% of a core", 10, "<", `window ${st.byRole.window.cpuPct.toFixed(1)} %, core ${st.byRole.core.cpuPct.toFixed(1)} %, WebView2 ${st.byRole.webview.cpuPct.toFixed(1)} %`);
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
  } finally {
    await app?.quit();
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

  const table = format(rows);
  console.log("\n" + table + "\n");
  const out = process.env.KD_MEASURE_JSON || join(runDir(), "measure.json");
  writeFileSync(out, JSON.stringify({ at: new Date().toISOString(), rows, details }, null, 2));
  console.log("written: " + out);
  await testInfo.attach("measure.txt", { body: table, contentType: "text/plain" });
});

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
  const lines = [`${"What".padEnd(w)}  ${"Measured".padStart(12)}  ${"Target".padEnd(22)}  Result`, "-".repeat(w + 50)];
  for (const r of rows) {
    const m = r.measured === null ? "-" : `${r.measured} ${r.unit}`;
    const res = r.pass === null ? "" : r.pass ? "pass" : "FAIL";
    lines.push(`${r.what.padEnd(w)}  ${m.padStart(12)}  ${r.target.padEnd(22)}  ${res}${r.note ? "  (" + r.note + ")" : ""}`);
  }
  return lines.join("\n");
}
