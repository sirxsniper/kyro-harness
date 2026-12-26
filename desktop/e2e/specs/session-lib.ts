// What the session specs (session-app-*.spec.ts) share: the conversation,
// streaming, composer, palette, motion, themes, title bar, taskbar and
// status bar in the real window. A fake model script that plays each
// behaviour by the first words of the message, the session's state as
// the store keeps it, a docked card's option picked past its held-typing
// moment, the native window title, and a screenshot of each feature at
// its key state.

import { execFileSync } from "node:child_process";
import { mkdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { until } from "../lib/env.ts";

/** Where each feature's screenshot goes ($KD_SESSION_SHOTS, else the scratch folder of this run). */
export const shotsDir =
  process.env.KD_SESSION_SHOTS || "C:/Users/xSniper/AppData/Local/Temp/claude/D--Projects/ea699193-20c1-4f10-a949-c6ca73321e20/scratchpad/kd-shots/session";

/** A screenshot of the window at a feature's key state, named for it. */
export async function shot(app: App, name: string): Promise<void> {
  mkdirSync(shotsDir, { recursive: true });
  await app.page.screenshot({ path: join(shotsDir, name + ".png") });
}

export const model = { id: "fake-model", context: 131072, max_output: 32768, reasoning: true, loaded: true, efforts: ["low", "medium", "high"] };

const md = [
  "# Release notes",
  "",
  "Some **bold**, some *italic* and some `inline code`, a [link](https://example.com/docs).",
  "",
  "## Steps",
  "",
  "1. First step",
  "2. Second step",
  "",
  "- [x] done item",
  "- [ ] open item",
  "",
  "> a quoted line",
  "",
  "| Name | Value |",
  "| --- | --- |",
  "| alpha | 1 |",
  "",
  "```go",
  "package main",
  "",
  'func main() { println("hi") }',
  "```",
].join("\n");

/** One script for the session specs: each turn answers by the message's first words. */
export const script: Script = {
  models: [model, { id: "other-model", context: 65536, loaded: true }],
  turns: [
    { name: "markdown", match: { user: "(?i)^markdown" }, reply: [{ text: md }] },
    { name: "think", match: { user: "(?i)^think" }, reply: [{ reasoning: "Let me weigh the two options carefully before answering." }, { text: "Thought it through: option two." }] },
    // the answer written in the thinking, the reply only its suggestion (a model's slip, seen live)
    { name: "wordless", match: { user: "(?i)^say hello" }, reply: [{ reasoning: "A short hello. Hello from Kyro Desktop." }, { text: "\n\n<next>what can you do?</next>" }] },
    { name: "longthink", match: { user: "(?i)^ponder" }, reply: [{ reasoning: "First I read the code.\nThen I look at the tests.\nThen the build.\nThen the docs.\nThen the page.\n", tps: 40 }, { long_reasoning: 560, tps: 45 }, { text: "Pondered." }] },
    { name: "write", match: { user: "(?i)^write" }, reply: [{ reasoning: "I will write hello.txt." }, { text: "Writing it." }, { tool: "write_file", args: { file_path: "hello.txt", content: "Hello from the fake model.\n" } }] },
    { name: "edit", match: { user: "(?i)^edit" }, reply: [{ tool: "edit", args: { file_path: "notes.txt", old_string: "alpha", new_string: "omega" } }] },
    { name: "read", match: { user: "(?i)^read" }, reply: [{ tool: "read_file", args: { file_path: "README.md" } }, { tool: "read_file", args: { file_path: "notes.txt" } }] },
    { name: "shell", match: { user: "(?i)^shell" }, reply: [{ text: "Running it." }, { tool: "run_shell_command", args: { command: "echo session-shell-ok" } }] },
    { name: "fail", match: { user: "(?i)^fail" }, reply: [{ tool: "run_shell_command", args: { command: "exit 3" } }] },
    { name: "delete", match: { user: "(?i)^delete" }, reply: [{ tool: "run_shell_command", args: { command: "rm notes.txt" } }] },
    { name: "todo", match: { user: "(?i)^tasks" }, reply: [{ tool: "todo_write", args: { todos: [{ content: "Read the code", status: "completed" }, { content: "Write the change", status: "in_progress" }, { content: "Run the tests", status: "pending" }] } }] },
    { name: "ask", match: { user: "(?i)^ask me" }, reply: [{ tool: "ask_user", args: { question: "Which colour should the button be?", header: "Colour", options: [{ label: "Red", description: "Loud" }, { label: "Blue", description: "Calm", recommended: true }] } }] },
    { name: "long", match: { user: "(?i)^long" }, tps: 300, reply: [{ long: 1500 }] },
    { name: "slow", match: { user: "(?i)^slow" }, tps: 30, reply: [{ text: "Slowly " }, { long: 600 }] },
    { name: "hang", match: { user: "(?i)^hang" }, reply: [{ text: "Starting…" }, { hang: true }] },
    { name: "limit", match: { user: "(?i)^limit" }, headers: { "x-kyro-week-used-percent": "100" }, reply: [{ text: "That was the last one this week." }] },
    { name: "refuse", match: { user: "(?i)^refuse" }, finish: "refusal", reply: [{ text: "I can't help with that." }] },
    { name: "error", match: { user: "(?i)^break" }, reply: [{ error: { status: 400, message: "the request was bad" } }] },
    { name: "compact", match: { system: "(?i)summar" }, reply: [{ text: "## Summary\nThe user asked for fake replies; nothing else happened." }] },
    { name: "after-ask", match: { tool: "ask_user" }, reply: [{ text: "You answered: {{tool_result}}" }] },
    { name: "after-tool", match: { after: "tool" }, reply: [{ text: "Done: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

/** The project files the specs start with. */
export const files = { "README.md": "# Demo\n\nA demo project.\n", "notes.txt": "alpha\nbeta\n", "src/app.ts": "export const x = 1;\n" };

/** The session's state parts as the store keeps them. */
export async function state(app: App, id: string): Promise<Record<string, any>> {
  return (await app.transcript(id)).state;
}

/** The session's status state (idle, working, waiting, connecting …). */
export async function status(app: App, id: string): Promise<string> {
  return String((await state(app, id)).status?.state);
}

/** Waits until the session is idle (no turn, no card). */
export async function idle(app: App, id: string, ms = 30_000): Promise<void> {
  await expect.poll(() => status(app, id), { timeout: ms }).toMatch(/^(ready|idle)$/);
}

/** A control's value (mode, model, effort …). */
export async function control(app: App, id: string, name: string): Promise<unknown> {
  return ((await state(app, id)).controls ?? []).find((c: any) => c.name === name)?.value;
}

/** Picks a docked card's option by its number, past the card's held-typing moment. */
export async function pick(page: Page, n: number): Promise<void> {
  const option = page.getByRole("radio").filter({ hasText: new RegExp(`^\\s*${n}\\s`) }).first();
  await option.waitFor({ timeout: 20_000 });
  await page.waitForTimeout(700);
  await option.click();
}

/** The open docked card (a prompt the engine asks), if any. */
export function card(page: Page): Locator {
  return page.locator("[data-kdp-prompt]").first();
}

/** The conversation's text. */
export async function conversation(app: App): Promise<string> {
  return await app.page.getByRole("log", { name: "Conversation" }).innerText();
}

/** How many times a text is in the conversation. */
export async function countIn(app: App, text: string): Promise<number> {
  return (await conversation(app)).split(text).length - 1;
}

/** Runs a command from the palette (Ctrl K, its name, Enter). */
export async function palette(app: App, name: string, args = ""): Promise<void> {
  const page = app.page;
  await page.keyboard.press("Control+k");
  const dlg = page.getByRole("dialog", { name: "Command palette" });
  await expect(dlg).toBeVisible();
  await dlg.getByRole("combobox").or(dlg.locator("input")).first().fill("/" + name + (args ? " " + args : ""));
  await page.waitForTimeout(150);
  await page.keyboard.press("Enter");
}

/** Closes what is open (a dialog, a popover, a card, a view) with Esc, one at a time (never two at once: Esc Esc rewinds). */
export async function escape(page: Page, times = 1): Promise<void> {
  for (let i = 0; i < times; i++) {
    await page.keyboard.press("Escape");
    await page.waitForTimeout(800);
  }
}

/** Animations running in the page now. */
export async function running(page: Page): Promise<number> {
  return await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running").length);
}

/** The window's title as Windows shows it (taskbar, Alt Tab). */
export function windowTitle(pid: number): string {
  try {
    // UTF-8 out: the title's dash (—) is not in the console's code page
    const ps = `[Console]::OutputEncoding=[Text.Encoding]::UTF8; (Get-Process -Id ${pid}).MainWindowTitle`;
    return execFileSync("powershell", ["-NoProfile", "-Command", ps], { encoding: "utf8", windowsHide: true, timeout: 15_000 }).trim();
  } catch {
    return "";
  }
}

/** Waits until the native window title matches. */
export async function waitTitle(app: App, want: RegExp, ms = 20_000): Promise<string> {
  return await until(`the window title ${want}`, () => {
    const t = windowTitle(app.pid);
    return want.test(t) ? t : undefined;
  }, ms, 400);
}

/** A JSON file, or undefined while it is not there (or half written). */
export function readJSON<T = any>(path: string): T | undefined {
  try {
    return JSON.parse(readFileSync(path, "utf8")) as T;
  } catch {
    return undefined;
  }
}

/** The window's own prefs file. */
export const prefsFile = (app: App) => join(app.home.dir, "desktop", "prefs.json");

/** Waits until prefs.json holds what pred wants. */
export async function waitPrefs(app: App, pred: (p: any) => boolean, what = "prefs.json changed", ms = 15_000): Promise<any> {
  return await until(what, () => {
    const p = readJSON(prefsFile(app));
    return p && pred(p) ? p : undefined;
  }, ms, 100);
}

/** The engine's settings.json. */
export const settingsFile = (app: App) => join(app.home.dir, "settings.json");

/** The composer card (the message box's group). */
export function box(page: Page): Locator {
  return page.locator("[data-testid=composer]");
}

/** A backend call the window made, as caught. */
export interface Caught {
  method: string;
  args: unknown[];
}

/**
 * Catches the window's calls to backend methods by their Go names
 * ("ClipboardWrite", "OpenExternal", "PickFiles" …): each is recorded and
 * answered in the page with `answers[method]` (JSON; empty when none),
 * never reaching the desktop (no browser, editor or clipboard of the
 * tester's is touched). Kept across reloads only for this page load.
 */
export async function catchCalls(app: App, answers: Record<string, unknown>): Promise<void> {
  await app.page.evaluate((answers) => {
    const w = window as any;
    w.__kdsCaught = w.__kdsCaught ?? [];
    w.__kdsAnswers = { ...(w.__kdsAnswers ?? {}), ...answers };
    if (w.__kdsFetch) return;
    const f = window.fetch;
    w.__kdsFetch = f;
    window.fetch = async (u: any, o: any) => {
      if (o && typeof o.body === "string") {
        try {
          const body = JSON.parse(o.body);
          const name = String(body?.args?.methodName ?? "");
          const m = Object.keys(w.__kdsAnswers).find((x) => name.endsWith("." + x));
          if (m) {
            w.__kdsCaught.push({ method: m, args: body.args.args ?? [] });
            const a = w.__kdsAnswers[m];
            if (a === undefined || a === null) return new Response("", { status: 200 });
            return new Response(JSON.stringify(a), { status: 200, headers: { "content-type": "application/json" } });
          }
        } catch {
          /* not a backend call */
        }
      }
      return f(u, o);
    };
  }, answers);
}

/** The calls caught so far (of one method, if given). */
export async function caught(app: App, method?: string): Promise<Caught[]> {
  const all: Caught[] = await app.page.evaluate(() => (window as any).__kdsCaught ?? []);
  return method ? all.filter((c) => c.method === method) : all;
}

/** Waits for a caught call of a method (whose first argument pred likes), and returns its arguments. */
export async function waitCaught(app: App, method: string, pred: (arg: any) => boolean = () => true): Promise<unknown[]> {
  return await until(`the window to call ${method}`, async () => (await caught(app, method)).find((c) => pred(c.args[0]))?.args, 15_000, 100);
}
