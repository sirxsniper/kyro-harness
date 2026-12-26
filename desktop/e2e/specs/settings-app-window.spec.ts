// The window's own behaviour Settings sets, in the real window: closing
// while Kyro works (Ask: the question, kept working in the background with
// the window hidden to the tray and brought back; Keep working in the
// background: hidden without a question, the turn finishing meanwhile;
// Stop and quit), a second window, and unseen idle sessions ended after
// the minutes set and opened again with their conversation.

import { spawnSync } from "node:child_process";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { until } from "../lib/env.ts";
import { addProject } from "../lib/home.ts";
import { idle, openSettings, shot, waitPrefs } from "./settings-lib.ts";

const script: Script = {
  models: [{ id: "fake-model", context: 131072, loaded: true }],
  turns: [{ name: "slow", match: { user: "(?i)^slow" }, reply: [{ text: "Working on it" }, { wait_ms: 8000 }, { text: " and done." }] }],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

/** Whether the app's main window is shown (Windows: a hidden window has no main window handle). */
function shown(app: App): boolean {
  const r = spawnSync("powershell", ["-NoProfile", "-Command", `(Get-Process -Id ${app.pid}).MainWindowHandle`], { encoding: "utf8", windowsHide: true });
  return r.stdout.trim() !== "0" && r.stdout.trim() !== "";
}

/** Starts a slow turn and waits until the session works. */
async function work(app: App, id: string, text: string): Promise<void> {
  await app.sendMessage(text);
  await until("the session working", async () => (await app.transcript(id)).state.status?.state === "working", 20_000);
}

test("closing while Kyro works: Ask, the background with the window hidden and brought back, Stop and quit", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  expect(shown(app)).toBe(true);

  // Ask (the default): the question names the work; Keep working keeps the window.
  await work(app, id, "slow one");
  await page.getByRole("button", { name: "Close", exact: true }).click();
  const quit = page.getByRole("dialog").filter({ hasText: "Quit Kyro Desktop?" });
  await expect(quit).toBeVisible();
  await shot(app, "window-close-ask");
  await quit.getByRole("button", { name: "Keep working", exact: true }).click();
  await expect(quit).toHaveCount(0);
  expect(app.proc.exitCode).toBeNull();
  // Again: Keep working in the background hides the window; the turn finishes unseen.
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await quit.getByRole("button", { name: "Keep working in the background" }).click();
  await until("the window hidden", () => !shown(app), 15_000);
  await app.waitForItem(id, (it) => it.kind === "turn_end", "the turn's end while hidden", 30_000);
  // Brought back (as the tray's item or a second start does).
  await app.front();
  await until("the window shown again", () => shown(app), 15_000);
  await app.waitForText("Working on it and done.");

  // Keep working in the background, set in Settings: hidden without a question.
  const sec = await openSettings(app, "behaviour");
  await sec.getByRole("radiogroup", { name: "Closing while Kyro works" }).getByRole("radio", { name: "Keep working in the background" }).click();
  await waitPrefs(app, (p) => p.closeWhileWorking === "background");
  await page.keyboard.press("Escape");
  await work(app, id, "slow two");
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await until("the window hidden", () => !shown(app), 15_000);
  await expect(quit).toHaveCount(0);
  await app.front();
  await until("the window shown again", () => shown(app), 15_000);
  await idle(app, id, 30_000);

  // Stop and quit: the app ends with its session.
  const again = await openSettings(app, "behaviour");
  await again.getByRole("radiogroup", { name: "Closing while Kyro works" }).getByRole("radio", { name: "Stop and quit" }).click();
  await waitPrefs(app, (p) => p.closeWhileWorking === "stop");
  await page.keyboard.press("Escape");
  await work(app, id, "slow three");
  const exited = new Promise<void>((r) => app.proc.once("exit", () => r()));
  await page.getByRole("button", { name: "Close", exact: true }).click().catch(() => undefined);
  await Promise.race([exited, new Promise((r) => setTimeout(r, 20_000))]);
  expect(app.proc.exitCode).not.toBeNull();
});

test("a second window: Ctrl Shift N opens one; closing it leaves the first", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const before = app.browser.contexts().flatMap((c) => c.pages()).length;
  await app.composer().click();
  await page.keyboard.press("Control+Shift+n");
  const second = await until("the second window's page", () => {
    const pages = app.browser.contexts().flatMap((c) => c.pages()).filter((p) => !p.url().startsWith("about:") && !p.url().startsWith("devtools:"));
    return pages.length > before ? pages.find((p) => p !== page) : undefined;
  }, 20_000);
  await second.waitForLoadState("domcontentloaded");
  await expect(second.getByRole("button", { name: "Close", exact: true })).toBeVisible({ timeout: 20_000 });
  await second.screenshot({ path: `${process.env.KD_SETTINGS_SHOTS || "."}/window-second.png` }).catch(() => undefined);
  await second.getByRole("button", { name: "Close", exact: true }).click();
  await until("the second window closed", () => second.isClosed() || !app.browser.contexts().flatMap((c) => c.pages()).includes(second), 15_000);
  // The first goes on.
  expect(app.proc.exitCode).toBeNull();
  await app.sendMessage("still here");
  await app.waitForText("Fake reply to: still here");
});

test("unseen idle sessions end after the minutes set, and open again with their conversation", async ({ launch }) => {
  test.setTimeout(240_000);
  const app = await launch({ script, prefs: { idleSessionMinutes: 1 } });
  const page = app.page;
  const first = (await app.sessions())[0].id;
  const other = addProject(app.home, "other", { "README.md": "# Other\n" });
  // A second session in another project, with a conversation; the first stays on screen.
  const b = await app.call("OpenSession", { folder: other });
  await until("the second ready", async () => (await app.sessions()).find((s) => s.id === b.id && s.state === "ready"), 30_000);
  await app.command(b.id, { type: "send_message", text: "remember the word marigold" });
  await app.waitForItem(b.id, (it) => it.kind === "turn_end", "the second's turn", 30_000);
  await page.locator("body").click({ position: { x: 700, y: 400 } }).catch(() => undefined);
  await app.call("Focus", first, true);
  // About a minute later the unseen one ends (its conversation saved); the one on screen stays.
  await until("the unseen idle session ended", async () => !(await app.sessions()).some((s) => s.id === b.id), 150_000, 1000);
  expect((await app.sessions()).some((s) => s.id === first)).toBe(true);
  const convs = await app.call("Conversations", other);
  const conv = convs.find((c: any) => /marigold/.test(c.title));
  expect(conv, JSON.stringify(convs)).toBeTruthy();
  await shot(app, "window-idle-session-ended");
  // Opened again: its history is back.
  const again = await app.call("OpenSession", { folder: other, conversation: conv.path });
  await until("the history back", async () => (await app.transcript(again.id)).items.some((it) => JSON.stringify(it.fields).includes("marigold")), 30_000);
});
