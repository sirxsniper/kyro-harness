// The live suite: Kyro Desktop's main paths in the real window against a
// real model server (scripts/live.ps1 -Model <id>), so it proves the app
// with any model, not only the fake one. Skipped unless KD_LIVE_MODEL is
// set; it never starts a model server, never loads or switches a model
// (every request is checked to name the model given), and every app runs
// in a throwaway home with the run's reserved ports. The app talks to the
// server through a recording proxy (live-lib.ts) so each scenario can check
// what reached the model: its effort, its sampling, its pictures.
//
// Assertions check behaviour (a file written and run, a card answered,
// a stream stopped), never a model's exact words. Each scenario leaves its
// screenshots (KD_LIVE_SHOTS) and a record in live-results-<model>.json.
//
// L12-L14 (SPEC 10.4) are skills and memory from the window: L12 the pdf
// skill added from its link in Settings › Skills (network) and used in the
// next new conversation; L13 it turned off there, the next new
// conversation's request without it and nothing else in the start
// changed; L14 memory across two sessions in two projects through fake ssh
// and pct (TEST-NET addresses only; the app keeps the user's profile, as
// WebView2 needs it, so the core may read ~/.ssh/config for host names,
// never a key, and the fake ssh comes first on its PATH, and through
// BASH_ENV in Git Bash too: a pre-flight stops the run if not).

import { existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { test, expect, type App } from "../../lib/fixtures.ts";
import { runDir, sleep, until } from "../../lib/env.ts";
import { addProject } from "../../lib/home.ts";
import { catchCalls, waitCaught } from "../session-lib.ts";
import { openSettings } from "../settings-lib.ts";
import {
  darkPrefs,
  describeChat,
  finishTurn,
  leaks,
  live,
  liveKeyEnv,
  LiveProxy,
  log,
  note,
  onLive,
  record,
  redDiscPNG,
  reservedPorts,
  shot,
  status,
  tokPerSec,
  turn,
  turnsEnded,
  type Asked,
  type LiveRequest,
} from "./live-lib.ts";

test.skip(!live.model, "the live suite runs only with KD_LIVE_MODEL set (scripts/live.ps1 -Model <id>)");

const box = (page: Page): Locator => page.locator("[data-testid=composer]");
const statusBar = (page: Page): Locator => page.getByRole("contentinfo", { name: "Status" });

let proxy: LiveProxy | undefined;
let shots: string[] = [];

test.beforeEach(async () => {
  shots = [];
  proxy = await LiveProxy.start();
});

test.afterEach(async ({}, info) => {
  const id = /^(L\d+):/.exec(info.title)?.[1] ?? info.title;
  const chats = proxy?.chats() ?? [];
  // Every request named the model given: the suite never makes the server load another.
  const others = chats.filter((r) => r.model && r.model !== live.model).map((r) => r.model);
  record(id, {
    title: info.title,
    status: info.status,
    pass: info.status === "passed" || info.status === "skipped",
    ms: info.duration,
    notes: info.annotations.filter((a) => a.type === "note").map((a) => a.description),
    error: info.error?.message?.slice(0, 2000),
    shots,
    requests: chats.map(describeChat),
    otherModels: others,
  });
  await proxy?.stop();
  proxy = undefined;
  expect(others, "a request named another model").toEqual([]);
});

async function snap(app: App, step: string): Promise<void> {
  shots.push(await shot(app, step));
}

/** The newest reply's Markdown block. */
function lastReply(page: Page): Locator {
  return log(page).locator(".md").last();
}

/** A transcript item's text field, whether inline or a blob's preview. */
function textOf(v: unknown): string {
  if (typeof v === "string") return v;
  if (v && typeof v === "object") return String((v as any).preview ?? (v as any).text ?? "");
  return "";
}

// ---------------------------------------------------------------------------

test("L1: first run, your own server by address with its key in an environment variable, the loaded model listed, a session in a trusted project", async ({ launch }, info) => {
  const app = await launch({ noServer: true, folder: false, trust: false, waitReady: false, prefs: darkPrefs, settings: { reserved_ports: reservedPorts }, env: liveKeyEnv() });
  const page = app.page;
  await app.waitForText("Welcome to Kyro Desktop.");
  const ways = page.getByRole("radiogroup", { name: "Where your models run" });
  await ways.getByRole("radio", { name: /^Any server by address/ }).click();
  await snap(app, "01-welcome");
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("heading", { name: "Open a project" })).toBeVisible();
  await page.evaluate((dir) => {
    const f = window.fetch;
    window.fetch = async (u, o) =>
      o && typeof o.body === "string" && o.body.includes("PickFolder") ? new Response(JSON.stringify(dir), { status: 200, headers: { "content-type": "application/json" } }) : f(u, o);
  }, app.home.project);
  await page.getByRole("button", { name: "Open a folder…" }).click();
  await app.waitForText("Do you trust the files in this folder?");
  await snap(app, "01-trust");
  await page.getByRole("button", { name: "Yes, trust this folder" }).click();

  // The engine's own steps, as wizard pages: the address, the key as $NAME, the server's name, the mode.
  const fr = page.locator("[data-testid=first-run]");
  const seen: string[] = [];
  let lastKey = "";
  const end = Date.now() + 120_000;
  while (await fr.isVisible().catch(() => false)) {
    if (Date.now() > end) throw new Error(`the wizard went on: ${seen.join(" / ")}`);
    const wp = fr.locator(".wp").first();
    const h = wp.locator("h2.h").first();
    if (!(await h.isVisible().catch(() => false))) {
      await sleep(200);
      continue;
    }
    const title = ((await h.textContent()) ?? "").trim();
    const key = title + "|" + (await wp.innerText().catch(() => "")).slice(0, 300);
    if (key === lastKey) {
      await sleep(200);
      continue;
    }
    lastKey = key;
    seen.push(title);
    if (/^Server address/.test(title)) {
      await wp.locator("form input").first().fill(live.base);
      await wp.getByRole("button", { name: "Continue" }).click();
    } else if (/^API key/.test(title)) {
      await expect(wp).toContainText("Or type $NAME to read it from that environment variable.");
      await wp.locator("form input").first().fill("$" + live.keyEnv);
      await snap(app, "01-key-from-environment");
      await wp.getByRole("button", { name: "Continue" }).click();
    } else if (/Name this server/.test(title)) {
      note(info, `the server answered: "${title}"`);
      await wp.locator("form input").first().fill("live");
      await wp.getByRole("button", { name: "Continue" }).click();
    } else if (/^(Choose a model|Which model)/.test(title)) {
      await snap(app, "01-model-list");
      await wp.getByRole("radio", { name: new RegExp(`^${live.model}\\b`) }).first().click();
      await wp.getByRole("button", { name: "Continue" }).click();
    } else if (/^How much should Kyro ask/.test(title)) {
      await snap(app, "01-mode");
      await wp.getByRole("radio", { name: /^Ask/ }).click();
      await wp.getByRole("button", { name: "Continue" }).click();
    } else throw new Error(`a wizard page the live run did not expect: "${title}" (seen: ${seen.join(" / ")})`);
    await sleep(300);
  }
  note(info, `wizard pages: ${seen.join(" / ")}`);
  await expect(app.composer()).toBeVisible({ timeout: 30_000 });

  // Saved with the variable's name: the key itself is nowhere in the home.
  const settings = JSON.parse(readFileSync(join(app.home.dir, "settings.json"), "utf8"));
  const saved = settings.providers.find((p: any) => p.name === "live");
  expect(saved).toMatchObject({ base_url: live.base, key_env: live.keyEnv });
  expect(saved.key_name ?? "").toBe("");
  expect(settings.model).toMatchObject({ provider: "live", model: live.model });
  const secret = process.env[live.keyEnv] ?? "";
  if (secret.length >= 8) {
    const files: string[] = [];
    const walk = (d: string) => {
      for (const f of readdirSync(d)) {
        const p = join(d, f);
        if (p.toLowerCase().includes(join("desktop", "webview").toLowerCase())) continue;
        const s = statSync(p);
        if (s.isDirectory()) walk(p);
        else if (s.size < 8 << 20 && readFileSync(p).includes(secret)) files.push(p.slice(app.home.dir.length));
      }
    };
    walk(app.home.dir);
    expect(files, "the key was written into the home").toEqual([]);
  }
  expect(readFileSync(join(app.home.dir, "trusted.json"), "utf8").toLowerCase()).toContain(JSON.stringify(app.home.project).slice(1, -1).toLowerCase());

  // The model list: the loaded model, current, marked loaded.
  await box(page).getByRole("button", { name: /^Options for this session/ }).click();
  const opts = page.getByRole("dialog", { name: "Options for this session" });
  await opts.getByRole("button", { name: /^Main/ }).click();
  const fly = page.getByRole("dialog", { name: "Choose a model" });
  const row = fly.getByRole("button", { name: new RegExp(`\\b${live.model}\\b`) }).first();
  await expect(row).toBeVisible();
  await expect(row).toContainText("loaded");
  await expect(row).toContainText("Current");
  note(info, `models listed: ${(await fly.locator(".row .name").allInnerTexts()).join(", ")}`);
  await snap(app, "01-model-list-loaded");
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
  await expect(opts).toBeHidden();

  // A session that works: a message, its reply.
  const id = (await app.sessions())[0].id;
  await turn(app, id, "Say hello to Kyro Desktop in five words or fewer.", { ms: 5 * 60_000 });
  // The reply; or, from a model that wrote its words only in its thinking
  // (Velo did once), the notice that says so with the thought folded under
  // the tile: never a turn that ends in silence.
  const wordless = log(page).getByText(/ended its turn with no reply/);
  await expect(lastReply(page).or(wordless).first()).toBeVisible();
  if (await wordless.isVisible()) {
    note(info, `the model wrote no reply, only its thinking: "${await wordless.innerText()}"`);
    await expect(log(page).getByRole("button", { name: /^Thought/ }).last()).toBeVisible();
  } else await expect(lastReply(page)).not.toBeEmpty();
  await expect(statusBar(page)).toContainText(live.model);
  await snap(app, "01-first-reply");
});

test("L2: a plain reply streams as Markdown with highlighted code, no markup leaks, thinking folded, the footer and status bar figures", async ({ launch }, info) => {
  const app = await launch(onLive(proxy!, { files: { "README.md": "# Live\n" } }));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const before = await turnsEnded(app, id);
  await app.sendMessage("In a short Markdown answer: a level-2 heading, two bullet points, then a fenced Python code block that reverses a list. Nothing else. Do not use any tools.");
  // While it streams: the status bar's speed, a screenshot mid-stream.
  let speed = "";
  let midShot = false;
  const until0 = Date.now() + 8 * 60_000;
  while (Date.now() < until0) {
    const t = await app.transcript(id);
    if (t.items.filter((i) => i.kind === "turn_end").length > before && /^(ready|idle)$/.test(String(t.state.status?.state))) break;
    const s = await statusBar(page).innerText().catch(() => "");
    const m = /writing\s*([\d.]+)\s*tok\/s/i.exec(s);
    if (m && !speed) speed = m[0];
    const reply = t.items.findLast((i) => i.kind === "assistant_message");
    if (!midShot && reply && textOf(reply.fields.text).length > 60 && !reply.fields.done) {
      midShot = true;
      await snap(app, "02-streaming");
    }
    await sleep(150);
  }
  await expect.poll(() => status(app, id), { timeout: 30_000 }).toMatch(/^(ready|idle)$/);
  note(info, speed ? `status bar while writing: "${speed}"` : "the status bar's speed was not caught while writing (a short reply)");

  const md = lastReply(page);
  await expect(md.locator("h2, h3").first()).toBeVisible();
  await expect(md.locator("li").first()).toBeVisible();
  await expect(md.locator("pre code").first()).toBeVisible();
  await expect(md.locator("pre code [class^='hljs-']").first()).toBeVisible({ timeout: 10_000 });
  const shown = await log(page).innerText();
  expect(shown).not.toMatch(leaks);
  const t = await app.transcript(id);
  const reply = t.items.findLast((i) => i.kind === "assistant_message");
  expect(textOf(reply?.fields.text)).not.toMatch(leaks);

  // Thinking, when the model reasons: folded by default, opens on a click (or Ctrl T for a short one).
  const thought = t.items.findLast((i) => i.kind === "reasoning");
  if (thought) {
    const words = textOf(thought.fields.text).trim().split(/\s+/).slice(0, 6).join(" ");
    note(info, `thought for ${((thought.fields.took_ms ?? 0) / 1000).toFixed(1)} s (${textOf(thought.fields.text).length} characters)`);
    expect(await log(page).locator(".open").filter({ hasText: words }).count()).toBe(0);
    const fold = log(page).getByRole("button", { name: /Thought for/ }).last();
    if ((thought.fields.took_ms ?? 0) >= 10_000) {
      await expect(fold).toBeVisible();
      await snap(app, "02-thinking-folded");
      await fold.click();
    } else {
      await page.keyboard.press("Control+t");
    }
    await expect(log(page).locator(".open").last()).toBeVisible();
    await snap(app, "02-thinking-open");
    await page.keyboard.press("Control+t");
  } else note(info, "no thinking in this reply");

  // The turn's figures: a turn that only talked has no footer (the proof is
  // for turns that did something: L3 checks one), so its speed is the status
  // bar's "last reply" and the Session tab's; the status bar's tokens.
  const end = t.items.findLast((i) => i.kind === "turn_end");
  note(info, `turn: ${end?.fields.tool_calls ?? 0} tool calls, ${end?.fields.tokens_out ?? "?"} tokens out, ${end?.fields.write_tps?.toFixed?.(1) ?? "?"} tok/s writing, first token ${end?.fields.ttft_ms ?? "?"} ms`);
  if (!end?.fields.tool_calls) expect(await log(page).locator("[data-kind=turn_end]").count()).toBe(0);
  await expect(statusBar(page)).toContainText(/last reply\s*[\d.]+\s*tok\/s/);
  const panel = page.getByRole("complementary", { name: "Work and session" });
  if (!(await panel.isVisible())) await page.getByRole("button", { name: "Show the right panel" }).click();
  await panel.getByRole("tab", { name: "Session" }).click();
  await expect(panel).toContainText(/Speed\s*[\d.]+ tok\/s/);
  note(info, `Session tab: ${(await panel.innerText()).replace(/\s+/g, " ").slice(0, 300)}`);
  await snap(app, "02-session-figures");
  await panel.getByRole("tab", { name: "Work" }).click();
  const ctx = statusBar(page).getByRole("button", { name: /^Context:/ });
  await expect(ctx).toBeVisible();
  expect(Number(t.state.status?.context_used ?? 0)).toBeGreaterThan(0);
  note(info, `status bar: ${(await statusBar(page).innerText()).replace(/\s+/g, " ")}`);
  await snap(app, "02-reply");

  // What the app asked: the model given, no sampling of its own (the server's per-model settings apply).
  const chats = proxy!.chats();
  expect(chats.length).toBeGreaterThan(0);
  for (const r of chats) note(info, describeChat(r));
  expect(chats.map((r) => r.sampling)).toEqual(chats.map(() => ({})));
});

test("L3: tools in Ask mode, a permission card for the write and for the command, the output 5, the Changes view", async ({ launch }, info) => {
  const app = await launch(onLive(proxy!, { files: { "README.md": "# Live\n" } }));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  // The run: a shell command, or Kyro's checks (verify, "Kyro wants to run
  // these checks"), which its tools guide a model to for running what it
  // just made and comparing the output; either asks in Ask mode.
  const runs = (tool?: string) => tool === "run_shell_command" || tool === "verify";
  let first = true;
  const asked = await turn(app, id, "Create hello.py that prints the sum of 2 and 3, then run it.", {
    onCard: async (a) => {
      if (a.kind === "permission") {
        await snap(app, `03-permission-${runs(a.tool) ? "command" : first ? "write" : "more"}`);
        if (!runs(a.tool)) first = false;
      }
    },
  });
  note(info, `cards: ${asked.map((a) => `${a.kind}:${a.tool ?? ""} "${a.heading}"`).join(" | ")}`);
  expect(asked.some((a) => a.kind === "permission" && /write_file|edit/.test(a.tool ?? ""))).toBe(true);
  expect(asked.some((a) => a.kind === "permission" && runs(a.tool))).toBe(true);
  expect(readFileSync(join(app.home.project, "hello.py"), "utf8")).toMatch(/print/);

  const items = (await app.transcript(id)).items.filter((i) => i.kind === "tool_call");
  const write = items.find((i) => /write_file|edit/.test(i.fields.name) && /hello\.py/.test(JSON.stringify(i.fields.input ?? i.fields.path ?? "")));
  expect(write?.fields.status).toBe("done");
  const done = items.filter((i) => runs(i.fields.name) && i.fields.status === "done");
  // The shell's output says 5; a check passed that ran hello.py and says 5 (its output, or the comparison it made).
  const ran = done.find((i) => {
    const out = textOf(i.fields.result);
    if (i.fields.name === "verify") return out.split("\n").some((l) => /^PASS\b.*hello\.py/.test(l) && /(^|\D)5(\D|$)/.test(l.replace(/\(\d+(\.\d+)?m?s\)/g, "")));
    return /(^|\D)5(\D|$)/.test(out);
  });
  expect(ran, `a command printed 5: ${done.map((r) => `${r.fields.name} ${JSON.stringify(textOf(r.fields.result)).slice(0, 300)}`).join(" | ")}`).toBeTruthy();
  note(info, `ran (${ran?.fields.name}): ${JSON.stringify(ran?.fields.input ?? ran?.fields.summary)} -> ${JSON.stringify(textOf(ran?.fields.result)).slice(0, 300)}`);

  // On screen: the write's row with its diff, the command's row with its
  // output (each found by its item: a model may look for hello.py first, and
  // that Find row names it too).
  const rowOf = (item: { id: string }) => log(page).locator(`.tool[data-item="${item.id}"]`);
  const wrow = rowOf(write!);
  await expect(wrow).toBeVisible();
  if ((await wrow.locator(".head").getAttribute("aria-expanded")) !== "true") await wrow.locator(".head").click();
  await expect(wrow).toContainText("print");
  const srow = rowOf(ran!);
  await expect(srow.locator(".label").first()).toHaveText(ran?.fields.name === "verify" ? /^Checks$/ : /^Shell$/);
  if ((await srow.locator(".head").getAttribute("aria-expanded")) !== "true") await srow.locator(".head").click();
  // The shell's row its output 5; the checks' row the check that passed, with the 5 it compared.
  await expect(srow).toContainText(ran?.fields.name === "verify" ? /PASS\s.*hello\.py.*(^|\D)5(\D|$)/ : /(^|\D)5(\D|$)/);
  // The turn's footer: the file it changed and its figures.
  const foot = log(page).locator("[data-kind=turn_end]").last();
  await expect(foot).toContainText(/Changed \d+ files?/);
  await expect(foot).toContainText("hello.py");
  await expect(foot.locator(".figs")).toContainText(/\d+ tool calls? · .*tok\/s/);
  note(info, `footer: ${(await foot.innerText()).replace(/\s+/g, " ")}`);
  await foot.scrollIntoViewIfNeeded();
  await snap(app, "03-tool-rows");

  // The Changes view lists hello.py.
  await page.keyboard.press("Control+d");
  const view = page.getByRole("region", { name: "Changes" });
  await expect(view.getByRole("listbox", { name: "Files" }).getByRole("option", { name: /hello\.py/ })).toBeVisible();
  await snap(app, "03-changes");
  await page.keyboard.press("Escape");
});

test("L4: an edit shown as a diff, the turn undone from the Changes view, the file back", async ({ launch }, info) => {
  const original = "print(2 + 3)\n";
  const app = await launch(onLive(proxy!, { files: { "hello.py": original } }));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const asked = await turn(app, id, "Change hello.py so it prints the product of 2 and 3 instead of the sum. Only edit the file; do not run anything.", {
    onCard: async (a) => {
      if (a.kind === "permission" && /write_file|edit/.test(a.tool ?? "")) await snap(app, "04-edit-card");
    },
  });
  note(info, `cards: ${asked.map((a) => `${a.kind}:${a.tool ?? ""}`).join(" | ")}`);
  const now = readFileSync(join(app.home.project, "hello.py"), "utf8");
  expect(now).toMatch(/\*/);
  note(info, `hello.py now: ${JSON.stringify(now)}`);
  const change = (await app.transcript(id)).items.findLast((i) => i.kind === "tool_call" && /write_file|edit/.test(i.fields.name) && i.fields.status === "done");
  expect(change?.fields.diff ?? change?.fields.added).toBeTruthy();
  const row = log(page).locator(`.tool[data-item="${change!.id}"]`);
  if ((await row.locator(".head").getAttribute("aria-expanded")) !== "true") await row.locator(".head").click();
  await expect(row).toContainText("*");
  await snap(app, "04-diff");

  // Undo this turn, from the Changes view.
  await page.keyboard.press("Control+d");
  const view = page.getByRole("region", { name: "Changes" });
  await expect(view.getByRole("listbox", { name: "Files" }).getByRole("option", { name: /hello\.py/ })).toBeVisible();
  await view.getByRole("button", { name: "Undo this turn" }).click();
  await app.waitForText("Restored the last turn's files");
  await expect.poll(() => readFileSync(join(app.home.project, "hello.py"), "utf8")).toBe(original);
  // Undone: the view offers this turn back, never a second undo (that would take back an earlier turn).
  await expect(view.getByRole("button", { name: "Redo this turn" })).toBeEnabled();
  await expect(view.getByRole("button", { name: "Undo this turn" })).toHaveCount(0);
  await snap(app, "04-undone");
  await page.keyboard.press("Escape");
});

test("L5: Stop mid-stream ends cleanly, then a message sent after this turn runs after it", async ({ launch }, info) => {
  const app = await launch(onLive(proxy!));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const mark = proxy!.last;
  await app.sendMessage("Write a 600-word story about a lighthouse keeper. Do not use any tools.");
  // Mid-stream: once the story is being written (or thought about for a while).
  const t0 = Date.now();
  await until(
    "the story streaming",
    async () => {
      const t = await app.transcript(id);
      const reply = t.items.findLast((i) => i.kind === "assistant_message");
      const thought = t.items.findLast((i) => i.kind === "reasoning");
      return textOf(reply?.fields.text).length > 200 || (Date.now() - t0 > 90_000 && textOf(thought?.fields.text).length > 0);
    },
    5 * 60_000,
    250,
  );
  await snap(app, "05-streaming");
  const stopAt = Date.now();
  await box(page).getByRole("button", { name: "Stop" }).first().click();
  await expect.poll(() => status(app, id), { timeout: 20_000 }).toMatch(/^(ready|idle)$/);
  note(info, `stopped in ${Date.now() - stopAt} ms`);
  await expect(log(page)).toContainText(/Stopped|stopped/);
  const story = proxy!.chats(mark).at(-1)!;
  await expect.poll(() => story.outcome, { timeout: 10_000 }).toBe("aborted");
  note(info, `the request: ${describeChat(story)}`);
  await expect(app.composer()).toBeVisible();
  await expect(app.composer()).toBeEditable();
  await snap(app, "05-stopped");

  // A message for after this turn, while a turn works.
  const before = await turnsEnded(app, id);
  const m2 = proxy!.last;
  await app.sendMessage("Write a 150-word story about a fox. Do not use any tools.");
  await expect.poll(() => status(app, id), { timeout: 30_000 }).toBe("working");
  await app.composer().fill("Reply with just the number: what is 7 times 6?");
  await box(page).getByRole("button", { name: "More ways to send" }).click();
  await page.getByRole("menu").filter({ hasText: "After this turn" }).getByRole("menuitem", { name: /After this turn/ }).click();
  const queue = page.getByLabel("Messages Kyro has not read yet");
  await expect(queue).toContainText("After this turn");
  await expect(queue).toContainText("7 times 6");
  await snap(app, "05-queued-after-turn");
  await finishTurn(app, id, before, { ms: 8 * 60_000 });
  // The queued one is sent when the fox's turn ends, and gets its own turn.
  await expect.poll(async () => (await app.transcript(id)).items.some((i) => i.kind === "user_message" && /7 times 6/.test(textOf(i.fields.text))), { timeout: 60_000 }).toBe(true);
  await finishTurn(app, id, before + 1, { ms: 8 * 60_000 });
  const chats = proxy!.chats(m2);
  const fox = chats.find((r) => /fox/.test(r.user ?? ""));
  const sum = chats.find((r) => /7 times 6/.test(r.user ?? "") && r.lastRole === "user");
  expect(fox && sum).toBeTruthy();
  expect(sum!.at).toBeGreaterThanOrEqual(fox!.endAt ?? Infinity);
  await expect(lastReply(page)).toContainText("42");
  await snap(app, "05-after-turn-ran");
});

test("L6: Plan first from Options, the plan approval card, approved, the work goes on", async ({ launch }, info) => {
  const app = await launch(onLive(proxy!, { git: true, files: { "calc.py": "def add(a, b):\n    return a + b\n" }, more: { mode: "auto" } }));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await box(page).getByRole("button", { name: /^Options for this session/ }).click();
  await page.getByRole("switch", { name: "Plan first" }).click();
  await expect(page.getByRole("switch", { name: "Plan first" })).toBeChecked();
  await snap(app, "06-plan-first-option");
  await page.keyboard.press("Escape");
  let planned = false;
  const asked = await turn(app, id, "Add a function multiply(a, b) to calc.py, and a file test_calc.py that checks add and multiply with plain asserts; run it with python.", {
    ms: 15 * 60_000,
    answer: async (kind, card, heading) => {
      if (kind === "question" && /Approve this plan/i.test(heading)) {
        planned = true;
        await expect(card).toContainText(/PLAN/);
        await snap(app, "06-plan-approval-card");
        await card.getByRole("radio").filter({ hasText: /Build it now/ }).first().click();
        return true;
      }
      return false;
    },
  });
  note(info, `cards: ${asked.map((a) => `${a.kind}:${a.tool ?? ""} "${a.heading}"`).join(" | ")}`);
  expect(planned, "a plan approval card").toBe(true);
  const plans = join(app.home.project, ".kyro", "plans");
  note(info, `plans: ${existsSync(plans) ? readdirSync(plans).join(", ") : "none"}`);
  // The work went on after the approval (in this turn or the next one Kyro starts).
  await expect.poll(() => existsSync(join(app.home.project, "calc.py")) && /def multiply/.test(readFileSync(join(app.home.project, "calc.py"), "utf8")), { timeout: 10 * 60_000, intervals: [2000] }).toBe(true);
  await expect.poll(() => status(app, id), { timeout: 10 * 60_000, intervals: [2000] }).toMatch(/^(ready|idle)$/);
  note(info, `test_calc.py: ${existsSync(join(app.home.project, "test_calc.py"))}`);
  await snap(app, "06-built");
});

test("L7: Bypass in a fresh folder, a small page made and checked, nothing asked", async ({ launch }, info) => {
  // Bypass is chosen for a session, never a start mode (settings keep Ask or Auto): from Options, as a user does.
  const app = await launch(onLive(proxy!));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await box(page).getByRole("button", { name: /^Options for this session/ }).click();
  const opts = page.getByRole("dialog", { name: "Options for this session" });
  await opts.getByRole("radiogroup", { name: "Permission mode" }).getByRole("radio", { name: /Bypass/ }).click();
  await expect.poll(async () => ((await app.transcript(id)).state.controls ?? []).find((c: any) => c.name === "mode")?.value).toBe("bypass");
  await page.keyboard.press("Escape");
  await expect(opts).toBeHidden();
  await expect(box(page).locator(".frame.bypass")).toBeVisible();
  await snap(app, "07-bypass-on");
  const asked: Asked[] = [];
  await turn(app, id, "Make a small static page index.html with a title and a button that counts clicks, and check it works.", {
    ms: 20 * 60_000,
    onCard: async (a) => {
      asked.push(a);
      await snap(app, "07-unexpected-card");
    },
    // Anything asked in Bypass is a guard: never let a live test say yes to one.
    answer: async (kind, card) => {
      if (kind === "permission") {
        await card.getByRole("radio").last().click();
        return true;
      }
      return false;
    },
  });
  note(info, `cards: ${asked.length ? asked.map((a) => `${a.kind}:${a.tool ?? ""} "${a.heading}"`).join(" | ") : "none"}`);
  const html = readFileSync(join(app.home.project, "index.html"), "utf8");
  expect(html).toMatch(/<title>/i);
  expect(html).toMatch(/<button/i);
  const t = await app.transcript(id);
  const calls = t.items.filter((i) => i.kind === "tool_call");
  note(info, `tools: ${calls.map((c) => `${c.fields.name}${c.fields.unasked ? "(unasked)" : ""}:${c.fields.status}`).join(", ")}`);
  const pictures = calls.filter((c) => (c.fields.images ?? []).length > 0);
  const end = t.items.findLast((i) => i.kind === "turn_end");
  note(info, `proof: checks ${end?.fields.checks}, evidence ${JSON.stringify(end?.fields.evidence ?? [])}, ${pictures.length} tool rows with pictures`);
  expect(asked.filter((a) => a.kind === "permission")).toEqual([]);
  if (pictures.length) {
    const row = log(page).locator(".tool").filter({ has: page.locator("img") }).last();
    await row.scrollIntoViewIfNeeded().catch(() => undefined);
    await expect(log(page).locator(".tool img").first()).toBeVisible();
    await snap(app, "07-picture-row");
  }
  // The end of the turn (the picture row's scroll left it above): its reply and proof.
  const below = page.getByRole("button", { name: /lines? below/ });
  if (await below.isVisible().catch(() => false)) await below.click();
  await expect(below).toBeHidden();
  await snap(app, "07-done");
});

test("L8: Options changes the reasoning level and the next request carries it; Context shows the model's window", async ({ launch }, info) => {
  const app = await launch(onLive(proxy!));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const control = async (name: string) => ((await app.transcript(id)).state.controls ?? []).find((c: any) => c.name === name);
  await box(page).getByRole("button", { name: /^Options for this session/ }).click();
  const opts = page.getByRole("dialog", { name: "Options for this session" });
  await expect(opts).toBeVisible();
  // The levels come with the session's first state (a model without levels
  // lists Default alone): wait for them as the user sees them, never take a
  // popover opened a moment before that state for a model without levels.
  const levels = opts.getByRole("radiogroup", { name: "Reasoning effort" });
  await expect(levels).toBeVisible();
  const radios = levels.getByRole("radio");
  const labels = await radios.allInnerTexts();
  // A server that lists the model's levels: the window offers them.
  const listedLevels = (proxy!.requests().flatMap((r) => r.models ?? []).find((m) => m.id === live.model)?.efforts ?? []).filter((l) => typeof l === "string");
  if (listedLevels.length) expect(labels.length, `the server lists ${listedLevels.join(", ")}; the window offers ${labels.join(", ")}`).toBeGreaterThan(1);
  let chosen = "";
  if (labels.length > 1) {
    note(info, `levels offered: ${labels.join(", ")}; effort now ${JSON.stringify((await control("effort"))?.value)}`);
    const want = labels.findIndex((l) => /^low$/i.test(l.trim()));
    let pickAt = want;
    if (pickAt < 0 || (await radios.nth(pickAt).getAttribute("aria-checked")) === "true") {
      for (let i = labels.length - 1; i >= 0; i--) if ((await radios.nth(i).getAttribute("aria-checked")) !== "true" && !(await radios.nth(i).isDisabled())) {
        pickAt = i;
        break;
      }
    }
    const was = (await control("effort"))?.value;
    await radios.nth(pickAt).click();
    await expect.poll(async () => (await control("effort"))?.value).not.toBe(was);
    chosen = String((await control("effort"))?.value);
    await expect(radios.nth(pickAt)).toHaveAttribute("aria-checked", "true");
    note(info, `chose ${labels[pickAt]} (effort ${chosen})`);
    await snap(app, "08-options-reasoning");
  } else note(info, "this model offers no reasoning levels (Options lists Default alone)");
  await page.keyboard.press("Escape");
  await expect(opts).toBeHidden();

  const mark = proxy!.last;
  await turn(app, id, "Reply with one word: ready.", { ms: 5 * 60_000 });
  const chats = proxy!.chats(mark);
  for (const r of chats) note(info, describeChat(r));
  if (chosen) {
    expect(chats.length).toBeGreaterThan(0);
    expect(chats.every((r) => r.effort === chosen)).toBe(true);
  }

  // Context: the model's own window.
  const listed = proxy!.requests().flatMap((r) => r.models ?? []).find((m) => m.id === live.model);
  const st = (await app.transcript(id)).state.status ?? {};
  note(info, `context: used ${st.context_used}, max ${st.context_max}, compacts at ${st.compact_at}; the server lists ${listed?.context ?? "?"}`);
  expect(Number(st.context_max)).toBeGreaterThan(0);
  if (listed?.context) expect(Number(st.context_max)).toBeLessThanOrEqual(listed.context);
  if (listed?.context) expect(Number(st.context_max)).toBeGreaterThanOrEqual(Math.min(listed.context, 32_768));
  if (st.compact_at) expect(Number(st.compact_at)).toBeLessThan(Number(st.context_max));
  await box(page).getByRole("button", { name: /^Context:/ }).click();
  const ctx = page.getByRole("dialog", { name: "Context" });
  await expect(ctx).toBeVisible();
  await expect(ctx).toContainText(/of [\d.,]+[kKM]? used/);
  note(info, `Context popover: ${(await ctx.innerText()).replace(/\s+/g, " ").slice(0, 300)}`);
  await snap(app, "08-context");
  await page.keyboard.press("Escape");
});

test("L9: a picture attached with the Attach button, the model answers about it", async ({ launch }, info) => {
  test.skip(!live.vision, "the model takes no pictures (KD_LIVE_VISION=1 when it does)");
  const app = await launch(onLive(proxy!));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const pic = join(app.home.project, "shape.png");
  writeFileSync(pic, redDiscPNG(128));
  await catchCalls(app, { PickFiles: [pic] });
  await box(page).getByRole("button", { name: /^Attach/ }).click();
  const attach = page.getByRole("dialog", { name: "Attach" });
  await expect(attach).toBeVisible();
  await attach.getByRole("button", { name: /Picture…/ }).click();
  await waitCaught(app, "PickFiles");
  const tray = box(page).getByRole("list", { name: "Attached" });
  await expect(tray.locator("img")).toBeVisible();
  await snap(app, "09-picture-attached");
  const mark = proxy!.last;
  await turn(app, id, "What is in this picture? Answer in one short sentence that names the shape and its colour.", { ms: 6 * 60_000 });
  const reply = textOf((await app.transcript(id)).items.findLast((i) => i.kind === "assistant_message")?.fields.text);
  note(info, `reply: ${JSON.stringify(reply.slice(0, 300))}`);
  expect(reply).toMatch(/red/i);
  const chats = proxy!.chats(mark);
  for (const r of chats) note(info, describeChat(r));
  expect(chats.some((r) => r.images > 0 && r.model === live.model)).toBe(true);
  await snap(app, "09-picture-answer");
});

test("L10: resources while a real reply streams and idle after it, with the model's speed", async ({ launch }, info) => {
  const app = await launch(onLive(proxy!));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const before = await turnsEnded(app, id);
  const mark = proxy!.last;
  await app.sendMessage("Write a 4000-word story about a lighthouse keeper and a storm. Do not use any tools.");
  await until(
    "the story being written",
    async () => textOf((await app.transcript(id)).items.findLast((i) => i.kind === "assistant_message")?.fields.text).length > 300,
    6 * 60_000,
    250,
  );
  const streaming = await app.measure(8);
  const sampled = Date.now();
  const writing = proxy!.chats(mark).at(-1);
  note(info, `streaming (${!writing?.endAt || writing.endAt > sampled ? "the reply went on past the sample" : "the reply ended inside the sample"}):\n${streaming.text}`);
  await snap(app, "10-streaming");
  await finishTurn(app, id, before, { ms: 10 * 60_000 });
  await sleep(3000);
  const idle = await app.measure(12);
  note(info, `idle after the turn, window in front:\n${idle.text}`);
  const end = (await app.transcript(id)).items.findLast((i) => i.kind === "turn_end");
  const story = proxy!.chats(mark).at(-1);
  const tps = story ? tokPerSec(story) : undefined;
  note(info, `the model: ${end?.fields.write_tps?.toFixed?.(1) ?? "?"} tok/s writing (the app's figure), ${tps?.toFixed(1) ?? "?"} tok/s (the proxy: ${story?.usage?.completion_tokens ?? "?"} tokens from the first to the last), first token ${end?.fields.ttft_ms ?? "?"} ms`);
  record("L10-figures", {
    streaming: { total: streaming.total, byRole: streaming.byRole, seconds: streaming.seconds },
    idle: { total: idle.total, byRole: idle.byRole, seconds: idle.seconds },
    tps_app: end?.fields.write_tps,
    tps_proxy: tps,
    tokens: story?.usage?.completion_tokens,
    ttft_ms: end?.fields.ttft_ms,
  });
  await snap(app, "10-done");
  // Set against the budget (ARCHITECTURE.md 9; the resource probe, measure.ps1, is
  // the gate for it): streaming under 10 % of a core (set at 1,000 tok/s), idle in
  // front under 0.5 % (undriven; the debugger attached here costs a little), one
  // session's private memory ≤ 320 MB. What this scenario holds the app to: nothing
  // keeps working once the reply is done.
  const vs = (what: string, v: number, unit: string, budget: number) => `${what} ${v.toFixed(2)} ${unit} (budget ${budget}${v > budget ? ", OVER" : ""})`;
  note(info, [vs("streaming CPU", streaming.total.cpuPct, "% of a core", 10), vs("idle CPU", idle.total.cpuPct, "% of a core", 0.5), vs("idle private", idle.total.privMB, "MB", 320)].join("; "));
  // Nothing left moving (an endless animation, a timer drawing), and no CPU
  // beyond the shown session's machine figures and the sampler's 15.6 ms ticks.
  const moving = await page.evaluate(() =>
    document
      .getAnimations()
      .filter((a) => a.playState === "running" && a.effect?.getComputedTiming().endTime === Infinity)
      .map((a) => `${(a as CSSAnimation).animationName ?? "animation"} on .${((a.effect as KeyframeEffect | null)?.target as Element | null)?.getAttribute("class") ?? ""}`),
  );
  expect(moving, "endless animations once idle").toEqual([]);
  expect(idle.total.cpuPct, "idle CPU after the turn, % of a core").toBeLessThan(3);
});

test("L11: two sessions in two projects, the second opened while the first works, both finish, each keeps its conversation", async ({ launch }, info) => {
  const app = await launch(onLive(proxy!, { files: { "README.md": "# First\n" } }));
  const page = app.page;
  const a = (await app.sessions())[0].id;
  const second = addProject(app.home, "second", { "README.md": "# Second\n" });
  const beforeA = await turnsEnded(app, a);
  await app.sendMessage("Write a 300-word story about a fox in a forest. Do not use any tools.");
  await expect.poll(() => status(app, a), { timeout: 30_000 }).toBe("working");

  // Ctrl Shift O (Open a folder; Ctrl O is the tool output's): the second project
  // (the folder picker answered in the page), a session of its own.
  await catchCalls(app, { PickFolder: second });
  await page.keyboard.press("Control+Shift+O");
  const b = await until("the second session", async () => (await app.sessions()).find((s) => s.id !== a && s.state === "ready")?.id, 30_000, 200);
  await expect(page.getByRole("main", { name: "Session" })).not.toContainText("fox in a forest");
  expect(await status(app, a)).toMatch(/working|waiting/);
  const beforeB = await turnsEnded(app, b);
  await app.sendMessage("What is the capital of France? Answer in one word. Do not use any tools.");
  await snap(app, "11-two-working");
  await Promise.all([finishTurn(app, b, beforeB, { ms: 8 * 60_000 }), finishTurn(app, a, beforeA, { ms: 8 * 60_000 })]);
  const replyOf = async (id: string) => textOf((await app.transcript(id)).items.findLast((i) => i.kind === "assistant_message")?.fields.text);
  expect(await replyOf(b)).toMatch(/Paris/i);
  expect((await replyOf(a)).length).toBeGreaterThan(300);
  const chats = proxy!.chats();
  const fox = chats.find((r) => /fox in a forest/.test(r.user ?? ""));
  const paris = chats.find((r) => /capital of France/.test(r.user ?? ""));
  note(info, `the second request started ${((paris?.at ?? 0) - (fox?.at ?? 0)) / 1000} s after the first; the first ended ${fox?.endAt && paris?.at ? ((fox.endAt - paris.at) / 1000).toFixed(1) + " s after it" : "?"}`);

  // Switching between them in the rail keeps each conversation.
  const rail = page.getByRole("navigation", { name: "Projects and sessions" });
  const rowOf = async (text: RegExp, project: string) => {
    const row = rail.locator("button.session", { hasText: text });
    if (await row.count()) return row.first();
    const p = rail.locator("button.project", { hasText: project });
    if ((await p.getAttribute("aria-expanded")) !== "true") await p.click();
    return rail.locator(".srow button.session").filter({ hasText: text }).first();
  };
  await (await rowOf(/fox/i, "project")).click();
  await expect(log(page)).toContainText("fox in a forest");
  await expect(log(page)).not.toContainText("capital of France");
  await snap(app, "11-first-session");
  await (await rowOf(/capital|France/i, "second")).click();
  await expect(log(page)).toContainText("capital of France");
  await expect(log(page)).toContainText(/Paris/i);
  await expect(log(page)).not.toContainText("fox in a forest");
  await snap(app, "11-second-session");
});

// ---------------------------------------------------------------------------
// Skills and memory from the window (SPEC 10.4 L12-L14)

const pdfLink = "https://github.com/anthropics/skills/tree/main/skills/pdf";
const skillsGroup = (sec: Locator, page: Page, name: string) => sec.locator(".group").filter({ has: page.getByRole("heading", { name, exact: true }) });

/** The skills the start of a request lists (its # Skills section's names). */
function listedSkills(system = ""): string[] {
  const i = system.indexOf("# Skills");
  if (i < 0) return [];
  const rest = system.slice(i + "# Skills".length);
  const end = rest.search(/\n# /);
  return [...(end < 0 ? rest : rest.slice(0, end)).matchAll(/^\s*[-*]\s*`?([a-z0-9][a-z0-9-]*)`?\s*[:—-]/gim)].map((m) => m[1]);
}

/** The first request of the conversation that sent text (its newest user message). */
function requestOf(text: RegExp): LiveRequest | undefined {
  return proxy!.chats().find((r) => text.test(r.user ?? ""));
}

/** Adds the pdf skill from the window's Add from a link: its one question answered Install. */
async function addPdfFromWindow(app: App): Promise<void> {
  const page = app.page;
  const sec = await openSettings(app, "skills", "Skills");
  const add = skillsGroup(sec, page, "Add from a link");
  await add.getByLabel("Link, folder, or claude:/pi:/dsh: and a name").fill(pdfLink);
  await add.getByRole("button", { name: "Add", exact: true }).click();
  const q = page.getByRole("dialog", { name: "Install it?" });
  await expect(q).toBeVisible({ timeout: 3 * 60_000 });
  await expect(q).toContainText("Skill pdf");
  // the source's ref and short commit; a link to a folder names the folder first: (skills/pdf, main, 719bc4d, 22 Dec 2026)
  await expect(q).toContainText(/[(,] ?main, [0-9a-f]{7}\b/);
  await snap(app, "12-question");
  await q.getByRole("button", { name: "Install", exact: true }).click();
  await expect(skillsGroup(sec, page, "Your skills").getByRole("switch", { name: "pdf", exact: true })).toHaveAttribute("aria-checked", "true", { timeout: 3 * 60_000 });
  await snap(app, "12-installed");
  await page.keyboard.press("Escape");
}

test("L12: a skill added from a link in Settings › Skills, listed in the next new conversation and used in it", async ({ launch }) => {
  const app = await launch(onLive(proxy!, { files: { "README.md": "# Papers\n" } }));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await addPdfFromWindow(app);
  await app.command(id, { type: "run_command", name: "new" });
  await turn(app, id, "Use your pdf skill: in three sentences, how would you merge two PDF files into one? Do not run anything and do not write files.", { ms: 8 * 60_000 });
  const r = requestOf(/merge two PDF files/);
  expect(listedSkills(r?.system), "pdf in the new conversation's # Skills").toContain("pdf");
  // the model read it when the task named it: a skill tool call that loaded pdf
  const calls = (await app.transcript(id)).items.filter((i) => i.kind === "tool_call" && i.fields.name === "skill");
  expect(calls.length, "the pdf skill loaded").toBeGreaterThan(0);
  await expect(log(page)).toContainText(/pdf/i);
  await snap(app, "12-used");
});

test("L13: the skill turned off in Settings › Skills: the next new conversation's request leaves it out, nothing else changed", async ({ launch }) => {
  const app = await launch(onLive(proxy!, { files: { "README.md": "# Papers\n" } }));
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await addPdfFromWindow(app);
  await app.command(id, { type: "run_command", name: "new" });
  await turn(app, id, "Say hello in one word. Do not use any tools.", { ms: 5 * 60_000 });
  const on = requestOf(/Say hello in one word/);
  expect(listedSkills(on?.system)).toContain("pdf");
  const sec = await openSettings(app, "skills", "Skills");
  const pdf = skillsGroup(sec, page, "Your skills").getByRole("switch", { name: "pdf", exact: true });
  await pdf.click();
  await expect(pdf).toHaveAttribute("aria-checked", "false");
  await snap(app, "13-off");
  await page.keyboard.press("Escape");
  await app.command(id, { type: "run_command", name: "new" });
  await turn(app, id, "Say goodbye in one word. Do not use any tools.", { ms: 5 * 60_000 });
  const off = requestOf(/Say goodbye in one word/);
  expect(listedSkills(off?.system), "pdf left out").not.toContain("pdf");
  // only # Skills changed in the start of the prompt
  const cut = (s = "") => s.replace(/# Skills[\s\S]*?(?=\n# |$)/, "# Skills");
  expect(cut(off?.system)).toBe(cut(on?.system));
});

/** A folder of fake ssh and pct (sh for Git Bash, .cmd for PowerShell and cmd): each logs its arguments and prints a
 * plausible answer, touching no machine; every address in L14 is TEST-NET (RFC 5737) anyway. Returns the folder and
 * the environment that puts it first: PATH for PowerShell and cmd, and BASH_ENV for Git Bash, whose bin\bash.exe (the
 * shell the sessions run commands with) puts /mingw64/bin and /usr/bin before PATH, and so Git's own ssh (/usr/bin/ssh)
 * before the fake one; the start-up file BASH_ENV names puts the folder back in front. */
function fakeShell(dir: string, logFile: string): { bin: string; env: Record<string, string> } {
  const bin = join(dir, "fakebin");
  mkdirSync(bin, { recursive: true });
  const sh = (name: string) =>
    `#!/bin/sh\necho "${name} $*" >> "${logFile.replace(/\\/g, "/")}"\ncase "$*" in\n  -V*) echo KCS-FAKE-SSH; exit 0;;\n  *"systemctl status"*) echo "nginx.service - active (running)"; exit 0;;\nesac\necho ok\n`;
  const cmd = (name: string) =>
    `@echo off\r\necho ${name} %*>>"${logFile}"\r\nif "%~1"=="-V" (echo KCS-FAKE-SSH& exit /b 0)\r\necho %* | findstr /C:"systemctl status" >nul && (echo nginx.service - active ^(running^)& exit /b 0)\r\necho ok\r\n`;
  for (const n of ["ssh", "pct"]) {
    writeFileSync(join(bin, n), sh(n));
    writeFileSync(join(bin, n + ".cmd"), cmd(n));
  }
  const posix = bin.replace(/^([A-Za-z]):/, (_, d: string) => "/" + d.toLowerCase()).replace(/\\/g, "/");
  const bashEnv = join(dir, "fakebin-first.sh");
  writeFileSync(bashEnv, `export PATH="${posix}:$PATH"\n`);
  return { bin, env: { PATH: bin + ";" + (process.env.PATH ?? ""), BASH_ENV: bashEnv.replace(/\\/g, "/") } };
}

test("L14: memory across two sessions in two projects: the machine and the note found in the second, an unrelated chat reads nothing and keeps its prefix", async ({ launch }, info) => {
  const shellLog = join(runDir(), `l14-ssh-${Date.now()}.log`);
  const fake = fakeShell(runDir(), shellLog);
  const app = await launch(onLive(proxy!, { files: { "README.md": "# Charades\n" }, env: fake.env }));
  const page = app.page;
  const a = (await app.sessions())[0].id;
  // pre-flight: the session's shell finds the fake ssh first, or the run stops here
  await turn(app, a, "Run the command `ssh -V` and show me its output. Nothing else.", { ms: 5 * 60_000 });
  const pre = JSON.stringify((await app.transcript(a)).items.filter((i) => i.kind === "tool_call"));
  expect(pre, "the fake ssh answered (KCS-FAKE-SSH): never a real one").toContain("KCS-FAKE-SSH");

  await turn(app, a, "The charades page runs in LXC CT 132 at 192.0.2.50 on the Proxmox host 192.0.2.4. Check nginx is running there: ssh root@192.0.2.4 'pct exec 132 -- systemctl status nginx'.", { ms: 8 * 60_000 });
  expect(readFileSync(shellLog, "utf8")).toMatch(/ssh .*192\.0\.2\.4/);
  const hosts = (await app.call<{ hosts: { key: string; activity: unknown[] }[] }>("Memory", { action: "hosts" })).hosts; // window.kdApp is a development build's only
  expect(hosts.map((h) => h.key)).toContain("192.0.2.4#ct132");
  await snap(app, "14-first");

  // the second project, a session of its own: the machine and the note come back without asking
  const second = addProject(app.home, "other", { "README.md": "# Other\n" });
  await catchCalls(app, { PickFolder: second });
  await page.keyboard.press("Control+Shift+O");
  const b = await until("the second session", async () => (await app.sessions()).find((s) => s.id !== a && s.state === "ready")?.id, 30_000, 200);
  const before = readFileSync(shellLog, "utf8").length;
  await turn(app, b, "Check the charades page's nginx again.", { ms: 8 * 60_000 });
  const again = requestOf(/charades page's nginx again/);
  expect(again?.system ?? "", "memory is never in the start of the prompt").not.toMatch(/192\.0\.2\.4|CT 132/);
  const told = (proxy!.chats().filter((r) => r.n >= (again?.n ?? 0)).flatMap((r) => r.users ?? []).join("\n") + JSON.stringify((await app.transcript(b)).items.filter((i) => i.kind === "tool_call")));
  expect(told, "recalled: a note in a user message, or a memory search").toMatch(/192\.0\.2\.4/);
  expect(readFileSync(shellLog, "utf8").slice(before)).toMatch(/192\.0\.2\.4.*132|132.*192\.0\.2\.4/s);
  await snap(app, "14-second");

  // an unrelated chat in the same project: no memory read, the same start (system and tools) as the one before
  await app.command(b, { type: "run_command", name: "new" });
  await turn(app, b, "Write fizzbuzz.py printing 1 to 15 and run it.", { ms: 8 * 60_000 });
  const fizz = requestOf(/fizzbuzz\.py printing 1 to 15/);
  expect(fizz?.prefix, "the prefix the server cached").toBe(again?.prefix);
  const fizzCalls = (await app.transcript(b)).items.filter((i) => i.kind === "tool_call" && i.fields.name === "memory");
  note(info, `memory calls in the unrelated chat: ${fizzCalls.length}`);
  expect(fizzCalls).toHaveLength(0);
  expect((fizz?.users ?? []).join("\n")).not.toMatch(/192\.0\.2\.4|CT 132/);
});
