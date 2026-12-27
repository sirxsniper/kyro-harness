// The window's own questions and calls, in the real window (boards
// FirstRun's trust, Dialogs, AgentsJobs): the folder trust question (yes
// and no), "Quit Kyro Desktop?" and "Close this session?" while Kyro works
// (keep working, and quit), "Run a task in the background" (a session of
// its own in the mode chosen), a background job stopped from the panel and
// named by the quit question, the toast of a session that needs you while
// another is on screen and its Open, a second launch's folder routed to
// its session, and an error toast that stays until closed. Each is checked
// where it lands: trusted.json, the sessions running, the files, the job.

import { spawnSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { addProject, appEnv } from "../lib/home.ts";

const model = { id: "fake-model", context: 131072, reasoning: true, loaded: true };

const script: Script = {
  models: [model],
  turns: [
    { name: "long", match: { user: "(?i)^long reply" }, tps: 60, reply: [{ long: 4000 }] },
    { name: "bg", match: { user: "(?i)^write the background file" }, reply: [{ tool: "write_file", args: { file_path: "background.txt", content: "made in the background\n" } }] },
    { name: "fail", match: { user: "(?i)^fail now" }, reply: [{ error: { status: 400, message: "the fake server refused this request" } }] },
    { name: "other", match: { user: "(?i)^write other" }, reply: [{ tool: "write_file", args: { file_path: "other.txt", content: "other\n" } }] },
    { name: "job", match: { user: "(?i)^start a job" }, reply: [{ text: "Starting it." }, { tool: "run_shell_command", args: { command: "ping -n 120 127.0.0.1", is_background: true } }] },
    { name: "job-started", match: { tool: "run_shell_command", tool_result: "(?i)job 1" }, tps: 60, reply: [{ text: "The job runs. " }, { long: 600 }] },
    { name: "after-tool", match: { after: "tool" }, reply: [{ text: "Told: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

async function shot(app: App, name: string): Promise<void> {
  if (process.env.KD_SHOTS) await app.page.screenshot({ path: join(process.env.KD_SHOTS, name + ".png") });
}

function trusted(app: App): Record<string, string> {
  try {
    return JSON.parse(readFileSync(join(app.home.dir, "trusted.json"), "utf8"));
  } catch {
    return {};
  }
}

const state = async (app: App, id: string) => String((await app.transcript(id)).state.status?.state);

test("folder trust: the question comes first and must be answered; yes trusts the folder", async ({ launch }) => {
  const app = await launch({ script, trust: false });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const dlg = page.getByRole("dialog").filter({ hasText: "Do you trust the files in this folder?" });
  await expect(dlg).toBeVisible({ timeout: 20_000 });
  await expect(dlg).toContainText(app.home.project);
  await expect(dlg).toContainText("Until you trust it: no instructions, commands, MCP servers, hooks, status line or code intelligence from this folder.");
  await expect(dlg.getByRole("button", { name: "No, close it" })).toBeVisible();
  await expect(dlg.getByRole("button", { name: "Yes, trust this folder" })).toBeVisible();
  await page.waitForTimeout(800);
  // the terminal's list starts on yes: so does the dialog's focus
  await expect(dlg.getByRole("button", { name: "Yes, trust this folder" })).toBeFocused();
  await shot(app, "dialogs-01-trust");
  // Esc does not close it: it must be answered.
  await page.keyboard.press("Escape");
  await page.waitForTimeout(400);
  await expect(dlg).toBeVisible();
  expect(Object.keys(trusted(app))).not.toContain(app.home.project);
  await dlg.getByRole("button", { name: "Yes, trust this folder" }).click();
  await expect(dlg).toBeHidden();
  await expect(app.composer()).toBeVisible({ timeout: 20_000 });
  await app.waitForText("Ready when you are");
  await expect.poll(() => Object.keys(trusted(app)).some((k) => k.toLowerCase() === app.home.project.toLowerCase())).toBe(true);
  // the session works there now
  await app.sendMessage("hello there");
  await app.waitForText("Fake reply to: hello there");
  expect((await app.sessions()).find((s) => s.id === id)?.state).toBe("ready");
});

test("folder trust: no closes the session and trusts nothing", async ({ launch }) => {
  const app = await launch({ script, trust: false });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const dlg = page.getByRole("dialog").filter({ hasText: "Do you trust the files in this folder?" });
  await expect(dlg).toBeVisible({ timeout: 20_000 });
  await page.waitForTimeout(800);
  await dlg.getByRole("button", { name: "No, close it" }).click();
  await expect(dlg).toBeHidden();
  await expect.poll(async () => (await app.sessions()).find((s) => s.id === id)?.state ?? "gone", { timeout: 20_000 }).toMatch(/ended|gone/);
  expect(Object.keys(trusted(app)).some((k) => k.toLowerCase() === app.home.project.toLowerCase())).toBe(false);
  expect((await app.fake!.chats()).length).toBe(0);
  await shot(app, "dialogs-02-trust-declined");
});

test("quit and close while Kyro works: keep working, and quit", async ({ launch }) => {
  const app = await launch({ prefs: { theme: "dark" }, script });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  await app.sendMessage("long reply please");
  await expect.poll(() => state(app, id)).toBe("working");

  // Ctrl Q asks first.
  await page.keyboard.press("Control+q");
  const quit = page.getByRole("dialog").filter({ hasText: "Quit Kyro Desktop?" });
  await expect(quit).toBeVisible();
  await expect(quit).toContainText("Kyro is working");
  await expect(quit).toContainText("Quitting stops it");
  await expect(quit.getByRole("button", { name: "Keep working", exact: true })).toBeVisible();
  await expect(quit.getByRole("button", { name: "Quit", exact: true })).toBeVisible();
  // the safe answer has the focus: Enter keeps working
  await expect(quit.getByRole("button", { name: "Keep working", exact: true })).toBeFocused();
  await shot(app, "dialogs-03-quit-while-working");
  await quit.getByRole("button", { name: "Keep working", exact: true }).click();
  await expect(quit).toBeHidden();
  expect(app.proc.exitCode).toBeNull();
  expect(await state(app, id)).toBe("working");

  // Esc is "keep working" too.
  await page.keyboard.press("Control+q");
  await expect(quit).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(quit).toBeHidden();
  expect(await state(app, id)).toBe("working");

  // The rail's Close the session asks too.
  await page.getByRole("button", { name: /^More for long reply/ }).first().click();
  await page.getByRole("menuitem", { name: "Close the session" }).click();
  const close = page.getByRole("dialog").filter({ hasText: "Close this session?" });
  await expect(close).toBeVisible();
  await expect(close).toContainText("Closing stops it.");
  await expect(close.getByRole("button", { name: "Keep working" })).toBeFocused();
  await shot(app, "dialogs-04-close-while-working");
  await close.getByRole("button", { name: "Keep working" }).click();
  await expect(close).toBeHidden();
  expect((await app.sessions()).find((s) => s.id === id)?.state).toBe("ready");

  // Quit: the app ends, and its session with it.
  await page.keyboard.press("Control+q");
  await expect(quit).toBeVisible();
  const exited = new Promise<number | null>((r) => app.proc.once("exit", (code) => r(code)));
  await quit.getByRole("button", { name: "Quit", exact: true }).click();
  await expect.poll(async () => (await Promise.race([exited.then(() => true), new Promise((r) => setTimeout(() => r(false), 500))])) as boolean, { timeout: 20_000 }).toBe(true);
});

test("run a task in the background: its own session in the mode chosen; Show brings it", async ({ launch }) => {
  const app = await launch({ script, git: true });
  const page = app.page;
  const first = (await app.sessions())[0].id;

  await page.getByRole("button", { name: "More ways to start" }).click();
  await page.getByRole("menuitem", { name: /Run a task in the background/ }).click();
  const dlg = page.getByRole("dialog").filter({ hasText: "Run a task in the background" });
  await expect(dlg).toBeVisible();
  const task = dlg.getByRole("textbox", { name: "Task" });
  await expect(task).toBeFocused();
  // Start with no task says so.
  await dlg.getByRole("button", { name: "Start" }).click();
  await expect(dlg.getByRole("alert")).toHaveText("Say what the task is.");
  await task.fill("write the background file");
  await dlg.getByRole("radio", { name: "Auto" }).click();
  await expect(dlg.getByRole("radio", { name: "Auto" })).toHaveAttribute("aria-checked", "true");
  await expect(dlg).toContainText(app.home.project);
  await shot(app, "dialogs-05-background-task");
  await dlg.getByRole("button", { name: "Start" }).click();
  await expect(dlg).toBeHidden();
  const toastBox = page.getByRole("region", { name: "Notices" });
  await expect(toastBox).toContainText("Running in the background");
  await shot(app, "dialogs-06-background-toast");

  // A second session, in Auto, wrote the file unasked; the one on screen stays.
  await expect.poll(async () => (await app.sessions()).length, { timeout: 20_000 }).toBe(2);
  const bg = (await app.sessions()).find((s) => s.id !== first)!;
  await expect.poll(() => existsSync(join(app.home.project, "background.txt")), { timeout: 30_000 }).toBe(true);
  expect((await app.transcript(bg.id)).state.status?.mode).toBe("auto");
  expect((await app.transcript(bg.id)).items.some((i) => i.kind === "permission")).toBe(false);
  expect((await app.transcript(first)).items.some((i) => i.kind === "user_message")).toBe(false);

  // Show (the toast's link) brings it on screen, and the toast goes.
  await toastBox.getByRole("button", { name: "Show" }).click();
  await app.waitForText("write the background file");
  await expect(page.getByRole("log", { name: "Conversation" })).toContainText("write the background file");
  await expect(toastBox).not.toContainText("Running in the background");

  // Another one: its toast (ok) waits while the pointer is on it, and goes
  // by itself 5 s after the pointer leaves.
  await page.getByRole("button", { name: "More ways to start" }).click();
  await page.getByRole("menuitem", { name: /Run a task in the background/ }).click();
  await expect(dlg).toBeVisible();
  await dlg.getByRole("textbox", { name: "Task" }).fill("say hello");
  await dlg.getByRole("button", { name: "Start" }).click();
  const okToast = toastBox.getByRole("status").filter({ hasText: "Running in the background" });
  await expect(okToast).toBeVisible();
  await okToast.hover();
  await page.waitForTimeout(6500);
  await expect(okToast).toBeVisible();
  await page.mouse.move(10, 400);
  await page.waitForTimeout(3000);
  await expect(okToast).toBeVisible();
  await expect(okToast).toBeHidden({ timeout: 5000 });
  await expect.poll(async () => (await app.sessions()).length, { timeout: 20_000 }).toBe(3);
});

test("a background job: running in the panel, named by the quit question, stopped from the panel", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.command(id, { type: "set_control", name: "mode", value: "auto" });

  await app.sendMessage("start a job");
  const job = await app.waitForItem(id, (i) => i.kind === "job" && i.fields.state === "running", "a running job");
  const panel = page.getByRole("complementary");
  await expect(panel.getByRole("heading", { name: "Running" })).toBeVisible({ timeout: 15_000 });
  await expect(panel).toContainText("ping -n 120 127.0.0.1");
  await shot(app, "dialogs-07-job-running");

  // While Kyro still works, the quit question names the job that stops too.
  await expect.poll(() => state(app, id)).toBe("working");
  await page.keyboard.press("Control+q");
  const quit = page.getByRole("dialog").filter({ hasText: "Quit Kyro Desktop?" });
  await expect(quit).toBeVisible();
  await expect(quit).toContainText("job 1 stops too");
  await shot(app, "dialogs-08-quit-names-job");
  await quit.getByRole("button", { name: "Keep working", exact: true }).click();
  await expect(quit).toBeHidden();
  expect(app.proc.exitCode).toBeNull();
  await expect.poll(() => state(app, id), { timeout: 30_000 }).toMatch(/^(ready|idle)$/);
  expect((await app.transcript(id)).items.find((i) => i.id === job.id)?.fields.state).toBe("running");

  // Stop, from the panel: two steps.
  await panel.getByRole("button", { name: /^Stop job/ }).first().click();
  await panel.getByRole("button", { name: "Stop it" }).click();
  await expect.poll(async () => (await app.transcript(id)).items.find((i) => i.id === job.id)?.fields.state, { timeout: 20_000 }).not.toBe("running");
  const ended = (await app.transcript(id)).items.find((i) => i.id === job.id)!;
  expect(ended.fields.stopped_by ?? ended.fields.state).toBeTruthy();
});

test("calls from a session not on screen: its toast and Open; a second launch's folder; an error toast stays until closed", async ({ launch }) => {
  const app = await launch({ prefs: { theme: "dark" }, script });
  const page = app.page;
  const first = (await app.sessions())[0].id;
  const other = addProject(app.home, "other");

  // A second session in another project, not shown; it asks (Ask mode).
  const info = await app.call<{ id: string }>("OpenSession", { folder: other });
  await expect.poll(async () => (await app.sessions()).find((s) => s.id === info.id)?.state, { timeout: 30_000 }).toBe("ready");
  await page.waitForTimeout(1000);
  const ack = await app.command(info.id, { type: "send_message", text: "write other" });
  expect(ack.status).not.toBe("refused");
  await app.waitForItem(info.id, (i) => i.kind === "permission" && !i.fields.resolved, "the other session's card");

  // The window says so: the alert, a toast with Open, the rail's dot.
  await app.waitForEvent("kd:alert", (d) => d.session === info.id);
  const notices = page.getByRole("region", { name: "Notices" });
  await expect(notices).toContainText("Kyro needs you · other");
  await expect(page.getByLabel("needs you").first()).toBeVisible();
  // the session on screen is still the first; its composer is free
  await expect(app.composer()).toBeVisible();
  await shot(app, "dialogs-09-needs-you-toast");
  await notices.getByRole("button", { name: "Open" }).click();
  const card = page.locator('[data-kdp="permission"]');
  await expect(card).toBeVisible();
  await expect(card.getByRole("heading")).toContainText("other.txt");
  await page.waitForTimeout(800);
  await card.getByRole("radio").nth(0).click();
  await expect.poll(() => existsSync(join(other, "other.txt")), { timeout: 20_000 }).toBe(true);

  // A third session, not shown, stops on an error: its call is a toast too.
  const third = addProject(app.home, "third");
  const info3 = await app.call<{ id: string }>("OpenSession", { folder: third });
  await expect.poll(async () => (await app.sessions()).find((s) => s.id === info3.id)?.state, { timeout: 30_000 }).toBe("ready");
  await page.waitForTimeout(1000);
  await app.command(info3.id, { type: "send_message", text: "fail now" });
  await app.waitForEvent("kd:alert", (d) => d.session === info3.id);
  // an error's toast is an alert, kept until closed
  await expect(notices.getByRole("alert").filter({ hasText: "Kyro stopped on an error · third" })).toBeVisible();
  await shot(app, "dialogs-09b-error-call-toast");
  await notices.getByRole("button", { name: "Open" }).last().click();
  await expect(page.getByRole("log", { name: "Conversation" })).toContainText("fail now");

  // A second launch with a folder (Explorer's "Open in Kyro Desktop") hands
  // it to this window, which starts a session there and shows it.
  const before = (await app.sessions()).map((s) => s.id);
  spawnSync(app.exe, [app.home.project], { env: appEnv(app.home), timeout: 15_000, windowsHide: true });
  await app.waitForEvent("kd:open", (d) => !!d.folder);
  await expect.poll(async () => (await app.sessions()).length, { timeout: 20_000 }).toBe(4);
  const opened = (await app.sessions()).find((s) => !before.includes(s.id))!;
  expect(opened.folder.toLowerCase()).toBe(app.home.project.toLowerCase());
  await expect(card).toBeHidden();
  await expect(app.composer()).toBeVisible();
  await app.waitForText("Ready when you are");
  void first;

  // The session on screen ends unasked (its core is gone, as in a crash):
  // its own bar says so in plain words, once (no toast repeating it), and
  // "Open it again" reopens it with the conversation kept.
  await app.sendMessage("hello before the end");
  await app.waitForText("Fake reply to: hello before the end");
  const core = (await app.sessions()).find((s) => s.id === opened.id)!;
  process.kill(core.pid);
  await app.waitForEvent("kd:session", (d) => d.session === opened.id && d.what === "ended");
  await expect(page.getByText("This session ended")).toBeVisible({ timeout: 15_000 });
  await expect(page.getByText(/Kyro stopped unexpectedly/).first()).toBeVisible();
  const err = notices.getByRole("alert").filter({ hasText: "The session ended" });
  await page.waitForTimeout(1500);
  await expect(err).toHaveCount(0);
  await shot(app, "dialogs-10-session-ended");
  await page.getByRole("button", { name: "Open it again" }).click();
  await expect.poll(async () => (await app.sessions()).filter((s) => s.state === "ready").length, { timeout: 30_000 }).toBe(4);
  await expect(app.composer()).toBeVisible();
  await expect(page.getByRole("log", { name: "Conversation" })).toContainText("hello before the end");

  // A session not on screen ends unasked: an error toast that stays until
  // closed, with Open, which shows that session and its bar.
  const core3 = (await app.sessions()).find((s) => s.id === info3.id)!;
  process.kill(core3.pid);
  await app.waitForEvent("kd:session", (d) => d.session === info3.id && d.what === "ended");
  await expect(err).toBeVisible({ timeout: 15_000 });
  await expect(err).toContainText(/Kyro stopped unexpectedly/);
  await page.waitForTimeout(6000);
  await expect(err).toBeVisible();
  await err.getByRole("button", { name: "Open" }).click();
  await expect(page.getByText("This session ended")).toBeVisible();
  await expect(page.getByRole("log", { name: "Conversation" })).toContainText("fail now");
});

test("fork from a message, and delete a saved conversation: each asked in its dialog", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const conv = async () => String((await app.transcript(id)).state.desktop?.conversation ?? "");

  await app.sendMessage("first message");
  await app.waitForText("Fake reply to: first message");
  await app.sendMessage("second message");
  await app.waitForText("Fake reply to: second message");
  // /fork waits for the turn to end (refused while Kyro works)
  await expect.poll(() => state(app, id)).toMatch(/^(ready|idle)$/);
  const original = await conv();
  expect(original).not.toBe("");

  // /fork: where from; Cancel changes nothing.
  await app.sendMessage("/fork");
  const fork = page.getByRole("dialog").filter({ hasText: "Fork a new session from where?" });
  await expect(fork).toBeVisible({ timeout: 15_000 });
  await expect(fork.getByRole("radio", { name: /All of it/ })).toBeVisible();
  await expect(fork.getByRole("radio", { name: /Before “second message”/ })).toBeVisible();
  await expect(fork).toContainText("The original session is kept. Files are not touched.");
  await page.waitForTimeout(800);
  await shot(app, "dialogs-11-fork");
  await fork.getByRole("button", { name: "Cancel" }).click();
  await expect(fork).toBeHidden();
  expect(await conv()).toBe(original);

  // Fork before the second message: a new conversation goes on from there,
  // the message back in the box; the original is kept.
  await app.sendMessage("/fork");
  await expect(fork).toBeVisible({ timeout: 15_000 });
  await page.waitForTimeout(800);
  await fork.getByRole("radio", { name: /Before “second message”/ }).click();
  await fork.getByRole("button", { name: "Fork" }).click();
  await expect(fork).toBeHidden();
  await expect.poll(conv, { timeout: 20_000 }).not.toBe(original);
  expect(existsSync(original)).toBe(true);
  await expect(app.composer()).toHaveValue(/second message/);
  const log = page.getByRole("log", { name: "Conversation" });
  await expect(log).not.toContainText("Fake reply to: second message");

  // A new session: the first conversations are saved and listed in the rail;
  // Delete asks first (Keep it has the focus), then the file is gone.
  await app.composer().fill("");
  await app.command(id, { type: "run_command", name: "new" });
  await expect.poll(async () => (await app.call<any[]>("Conversations", app.home.project)).length, { timeout: 20_000 }).toBeGreaterThanOrEqual(1);
  const saved = (await app.call<{ path: string; title: string; session?: string }[]>("Conversations", app.home.project)).find((c) => !c.session && c.path.toLowerCase() === original.toLowerCase());
  expect(saved, "the original conversation is listed").toBeTruthy();
  await app.call("Projects");
  const row = page.getByRole("button", { name: `More for ${saved!.title}`, exact: true });
  await expect(row).toBeVisible({ timeout: 15_000 });
  await row.click();
  await page.getByRole("menuitem", { name: /Delete/ }).click();
  const del = page.getByRole("dialog").filter({ hasText: `Delete “${saved!.title}”?` });
  await expect(del).toBeVisible();
  await expect(del).toContainText("It cannot be opened again.");
  await expect(del.getByRole("button", { name: "Keep it" })).toBeFocused();
  await shot(app, "dialogs-12-delete-conversation");
  await del.getByRole("button", { name: "Keep it" }).click();
  await expect(del).toBeHidden();
  expect(existsSync(saved!.path)).toBe(true);
  await row.click();
  await page.getByRole("menuitem", { name: /Delete/ }).click();
  await expect(del).toBeVisible();
  await del.getByRole("button", { name: "Delete it" }).click();
  await expect(del).toBeHidden();
  await expect.poll(() => existsSync(saved!.path), { timeout: 10_000 }).toBe(false);
});
