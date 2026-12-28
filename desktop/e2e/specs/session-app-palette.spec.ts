// The command palette in the real window (design spec 8b, board Palette):
// every command in its two columns, typing, aliases, Tab, the arrows, the
// title bar's search and Ctrl Shift P; then EVERY command run from it,
// each checked by what it really did: a view or popover of the window, a
// card the engine asks, a line in the conversation, a file written, the
// model asked with the command's prompt, the session renamed, a clean
// session, the clipboard (caught in the page), the app quitting.

import { existsSync, readdirSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { test, expect, type App } from "../lib/fixtures.ts";
import { box, caught, catchCalls, escape, files, idle, palette, script, shot, waitCaught } from "./session-lib.ts";

const dark = { theme: "dark", motion: "full" };

const withCommand = { ...files, ".kyro/commands/greet.md": "---\ndescription: Greet someone by name\n---\nSay hello to $ARGUMENTS in one line.\n" };

const dialog = (page: Page) => page.getByRole("dialog", { name: "Command palette" });

/** The docked card's title, once it shows. */
async function cardTitle(page: Page, want: RegExp): Promise<void> {
  await expect(page.locator("[data-kdp-prompt]")).toContainText(want);
}

/** A new line in the conversation that matches. */
async function said(app: App, want: string | RegExp): Promise<void> {
  await expect(app.page.getByRole("log", { name: "Conversation" })).toContainText(want);
}

/** No terminal box (╭─╮ │) ever reaches the conversation. */
async function noTerminalBoxes(app: App): Promise<void> {
  const text = await app.page.getByRole("log", { name: "Conversation" }).innerText();
  expect(text).not.toMatch(/[╭╮╰╯]/);
  expect(text).not.toMatch(/in a terminal/);
}

test("the palette: every group in two columns, filtering, aliases, arrows, Tab, the title bar's search and Ctrl Shift P", async ({ launch }) => {
  const app = await launch({ script, files: withCommand, prefs: dark });
  const page = app.page;

  await page.keyboard.press("Control+k");
  const d = dialog(page);
  await expect(d).toBeVisible();
  const list = d.getByRole("listbox", { name: "Commands" });
  for (const g of ["Work", "Your commands", "Session", "Project", "Settings"]) await expect(list.getByRole("heading", { name: g, exact: true })).toBeVisible();
  // every command of the catalogue the session offers is listed (ultracode and filter only for a console model)
  for (const n of ["plan", "build", "goal", "review", "init", "context", "compact", "reload", "diff", "undo", "redo", "rewind", "fork", "name", "host", "copy", "btw", "search", "remote-control", "resume", "new", "export", "memory", "instructions", "jobs", "repomap", "worktree", "bench", "mcp", "skills", "hooks", "plugins", "debug", "help", "exit", "settings", "model", "mode", "effort", "agents", "connect", "hotkeys", "greet"])
    await expect(list.locator(".row .name").filter({ hasText: new RegExp(`^/${n}$`) })).toHaveCount(1);
  for (const n of ["ultracode", "filter"]) await expect(list.locator(".row .name").filter({ hasText: new RegExp(`^/${n}$`) })).toHaveCount(0);
  // /goal's verbs are rows of their own
  await expect(list.getByRole("option", { name: "/goal status" })).toBeVisible();
  // keys and tags show on their rows
  await expect(list.getByRole("option", { name: /^\/diff/ })).toContainText("Ctrl");
  await shot(app, "palette-all-commands");

  // Typing filters to one column; the footer shows the usage line.
  const input = d.getByRole("combobox");
  await input.fill("dif");
  await expect(list.getByRole("option").first()).toContainText("/diff");
  await expect(d).toContainText("/diff [turn | earlier | session | uncommitted] · empty: this turn");
  await shot(app, "palette-filtered");
  // a name from another tool finds the command
  await input.fill("clear");
  await expect(list.getByRole("option").first()).toContainText("/new");
  await expect(list.getByRole("option").first()).toContainText("clear:");
  await input.fill("config");
  await expect(list.getByRole("option").first()).toContainText("/settings");
  // arrows move the choice; Tab completes the command with a space
  await input.fill("re");
  const first = await list.getByRole("option").nth(0).innerText();
  await input.press("ArrowDown");
  await expect(list.getByRole("option").nth(1)).toHaveAttribute("aria-selected", "true");
  await input.press("ArrowUp");
  await expect(list.getByRole("option").nth(0)).toHaveAttribute("aria-selected", "true");
  expect(first).toMatch(/^\/re/);
  await input.fill("diff");
  await input.press("Tab");
  await expect(input).toHaveValue("/diff ");
  // its arguments as rows
  await expect(list.getByRole("option", { name: "/diff session" })).toBeVisible();
  await input.fill("zzzz");
  await expect(d).toContainText("No command named /zzzz.");
  await page.keyboard.press("Escape");
  await expect(d).toBeHidden();

  // The title bar's search opens it; Ctrl Shift P opens it on "/".
  await page.getByRole("button", { name: "Search or run a command" }).click();
  await expect(d).toBeVisible();
  await page.keyboard.press("Escape");
  await page.keyboard.press("Control+Shift+P");
  await expect(d).toBeVisible();
  await expect(d.getByRole("combobox")).toHaveValue("/");
  // a click on the scrim closes it
  await page.mouse.click(10, 900);
  await expect(d).toBeHidden();
});

test("palette commands that open the window's own views and popovers", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark, git: true, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("write a file");
  await app.waitForText("Changed 1 file");
  await idle(app, id);

  // /diff and /diff session: the Changes view on that scope
  await palette(app, "diff");
  await expect(page.getByRole("tab", { name: "This turn" })).toHaveAttribute("aria-selected", "true");
  await escape(page);
  await palette(app, "diff", "session");
  await expect(page.getByRole("tab", { name: "This session" })).toHaveAttribute("aria-selected", "true");
  await escape(page);
  // /search: the find bar
  await palette(app, "search");
  await expect(page.getByRole("search")).toBeVisible();
  await escape(page);
  // /resume: the sessions view
  await palette(app, "resume");
  await app.waitForText(/1 session in project/);
  await escape(page);
  // /jobs: the work view
  await palette(app, "jobs");
  await expect(page.getByText("Nothing is running").or(page.getByText("Stop all")).first()).toBeVisible();
  await escape(page);
  // /help: keys and commands
  await palette(app, "help");
  await expect(page.getByRole("dialog", { name: /Keys and commands/ })).toBeVisible();
  await escape(page);
  // /settings and /hotkeys: the Settings page (on Keyboard for /hotkeys)
  await palette(app, "settings");
  await app.waitForText("Models and servers");
  await escape(page);
  await palette(app, "hotkeys");
  await expect(page.locator("section#set-keyboard")).toBeInViewport();
  await escape(page);
  // /context: the Context popover
  await palette(app, "context");
  await expect(page.getByRole("dialog", { name: "Context" })).toBeVisible();
  await escape(page);
  // /model: Options with the model flyout; /mode, /effort, /agents: Options
  await palette(app, "model");
  await expect(page.getByRole("dialog", { name: "Choose a model" })).toBeVisible();
  await escape(page, 2);
  for (const n of ["mode", "effort", "agents"]) {
    await palette(app, n);
    await expect(page.getByRole("dialog", { name: "Options for this session" })).toBeVisible();
    await escape(page);
  }
  // /mode auto with an argument: the engine sets it
  await palette(app, "mode", "bypass");
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("bypass");
  await palette(app, "mode", "ask");
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("ask");
  // /repomap: the code map drawer
  await palette(app, "repomap");
  await expect(page.getByRole("complementary", { name: /code map/i }).or(page.getByRole("dialog", { name: /code map/i })).first()).toBeVisible();
  await shot(app, "palette-repomap-drawer");
  await escape(page);
  // /mcp, /hooks, /plugins: Settings › Extensions; /skills: Settings › Skills; /connect: Settings › Models and servers
  for (const [n, sec] of [["mcp", "extensions"], ["skills", "skills"], ["hooks", "extensions"], ["plugins", "extensions"], ["connect", "models"]]) {
    await palette(app, n);
    await expect(page.locator(`section#set-${sec}`)).toBeInViewport();
    await escape(page);
    await expect(app.composer()).toBeVisible();
  }
  await shot(app, "palette-views-done");
  await noTerminalBoxes(app);
});

test("palette commands the engine runs: their lines, the files they write, the prompts the model gets", async ({ launch }) => {
  const app = await launch({ script, files: withCommand, prefs: dark, git: true, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const asked = async (re: RegExp) => await expect.poll(async () => (await app.fake!.chats()).some((r) => re.test(r.user ?? "")), { timeout: 20_000 }).toBe(true);

  // /plan, /build, /review, /init, your own /greet: each asks the model with its own prompt
  for (const [n, re] of [
    ["plan", /\[\/plan\]/],
    ["build", /\[\/build\]/],
    ["init", /\[\/init\]/],
  ] as const) {
    await palette(app, n);
    await asked(re);
    await idle(app, id, 40_000);
    await escape(page);
  }
  await palette(app, "review");
  await said(app, "Running /review in a reviewer subagent with a clean context.");
  await idle(app, id, 40_000);
  // the reviewer's item ends with it: no agent is left "running" in the transcript or the status bar
  await expect.poll(async () => (await app.transcript(id)).items.filter((i) => i.kind === "agent" && i.fields.state === "running").length).toBe(0);
  await expect(page.getByRole("contentinfo", { name: "Status" })).not.toContainText(/\d+ agents?/);
  await palette(app, "greet", "Ada");
  await asked(/Say hello to Ada in one line\./);
  await idle(app, id);

  // /undo and /redo: the files of the last turn go and come back
  await app.sendMessage("write a file");
  await app.waitForText("Changed 1 file");
  await idle(app, id);
  const hello = join(app.home.project, "hello.txt");
  expect(existsSync(hello)).toBe(true);
  await palette(app, "undo");
  await expect.poll(() => existsSync(hello)).toBe(false);
  await palette(app, "redo");
  await said(app, /Removed 1 new file from the last turn\./);
  await said(app, /Put back the changes the undo removed/);
  await expect.poll(() => existsSync(hello)).toBe(true);
  // /reload, /host, /worktree, /remote-control: their lines
  await palette(app, "reload");
  await said(app, /Reloaded: nothing new\./);
  await palette(app, "host");
  await said(app, "The tools work on this machine.");
  await palette(app, "worktree");
  await said(app, "This project has no worktrees yet.");
  await palette(app, "remote-control");
  await said(app, /Remote control works with your Kyro console/);
  // /export: the conversation saved as Markdown in the project
  await palette(app, "export");
  await said(app, /Saved the conversation to .*kyro-session-.*\.md/);
  expect(readdirSync(app.home.project).some((f) => /^kyro-session-.*\.md$/.test(f))).toBe(true);
  // /debug: a bug-report folder in the home, with no keys
  await palette(app, "debug");
  await said(app, /Saved for a bug report in/);
  expect(readdirSync(join(app.home.dir, "debug")).length).toBeGreaterThan(0);
  // /compact: the summary divider
  await palette(app, "compact");
  await said(app, /Conversation compacted/);
  await idle(app, id);
  await shot(app, "palette-engine-lines");
  await noTerminalBoxes(app);
});

test("palette commands that ask in a card: rewind, fork, memory, instructions, bench", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark, git: true });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("hello one");
  await app.waitForText("Fake reply to: hello one");
  await idle(app, id);

  await palette(app, "rewind");
  await cardTitle(page, /Go back to before which message\?/);
  await expect(page.locator("[data-kdp-prompt]")).toContainText("hello one");
  await shot(app, "palette-rewind-card");
  await escape(page);
  await palette(app, "fork");
  await expect(page.getByRole("dialog", { name: /Fork a new session from where\?/ })).toBeVisible();
  await shot(app, "palette-fork-dialog");
  await page.getByRole("button", { name: "Cancel" }).click();
  await palette(app, "memory");
  await cardTitle(page, /Memory · 0 yours · 0 this project · 0 machines/);
  await escape(page);
  await palette(app, "instructions");
  await cardTitle(page, /Instructions Kyro follows/);
  await escape(page);
  await palette(app, "bench");
  await cardTitle(page, /Bench: pick a test, or type your own prompt/);
  await shot(app, "palette-bench-card");
  await escape(page);
  await expect(page.locator("[data-kdp-prompt]")).toHaveCount(0);
  await idle(app, id);
});

test("palette commands that change the box or the session: goal, btw, name, copy, new", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await catchCalls(app, { ClipboardWrite: null });
  await app.sendMessage("hello there");
  await app.waitForText("Fake reply to: hello there");
  await idle(app, id);

  await palette(app, "goal");
  await expect(app.composer()).toHaveAttribute("placeholder", "What must be true when Kyro is done?");
  await box(page).getByRole("button", { name: "Leave goal mode" }).click();
  await palette(app, "btw");
  await expect(app.composer()).toHaveAttribute("placeholder", "Ask beside the work; nothing is kept");
  await box(page).getByRole("button", { name: "Leave the side question" }).click();

  // /copy: the last reply to the clipboard
  await palette(app, "copy");
  expect(String((await waitCaught(app, "ClipboardWrite"))[0])).toBe("Fake reply to: hello there");
  await expect(page.getByText(/Copied 1 line/).first()).toBeVisible();

  // /name needs a name: the palette writes "/name " for it; the session takes it everywhere
  await page.keyboard.press("Control+k");
  await dialog(page).getByRole("combobox").fill("name");
  await page.keyboard.press("Enter");
  await expect(dialog(page).getByRole("combobox")).toHaveValue("/name ");
  await page.keyboard.type("Palette named");
  await page.keyboard.press("Enter");
  await expect.poll(async () => (await app.transcript(id)).state.status?.title).toBe("Palette named");
  await expect(page.locator("header").getByText("Palette named").first()).toBeVisible();

  // /new: a clean session; the last one is kept for /resume
  const before = (await app.transcript(id)).state.desktop?.conversation;
  await palette(app, "new");
  await app.waitForText("Ready when you are");
  await expect.poll(async () => (await app.transcript(id)).state.desktop?.conversation).not.toBe(before);
  await expect(page.getByRole("log", { name: "Conversation" })).not.toContainText("hello there");
  const convs = (await app.call("Conversations", app.home.project)) as { title: string }[];
  expect(convs.some((c) => /Palette named|hello there/.test(c.title))).toBe(true);
  await shot(app, "palette-new-session");
  expect((await caught(app, "ClipboardWrite")).length).toBe(1);
});

test("while Kyro works the commands that wait are greyed and say why", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("slow reply please");
  await expect(box(page).getByRole("button", { name: "Stop" }).first()).toBeVisible();
  await page.keyboard.press("Control+k");
  const d = dialog(page);
  const plan = d.getByRole("option", { name: /^\/plan/ });
  await expect(plan).toHaveAttribute("aria-disabled", "true");
  await expect(plan).toContainText("Kyro is working; stop it first (Esc)");
  // a view still opens while it works
  await expect(d.getByRole("option", { name: /^\/diff/ })).not.toHaveAttribute("aria-disabled", "true");
  await shot(app, "palette-while-working");
  await d.getByRole("combobox").fill("plan");
  await page.keyboard.press("Enter");
  await expect(d.getByRole("alert")).toContainText("Kyro is working; stop it first (Esc)");
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
  await idle(app, id);
});

test("/exit quits Kyro Desktop", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const exited = new Promise<number | null>((r) => app.proc.once("exit", (c) => r(c)));
  await palette(app, "exit");
  const code = await Promise.race([exited, new Promise<string>((r) => setTimeout(() => r("still running"), 20_000))]);
  expect(code).not.toBe("still running");
});
