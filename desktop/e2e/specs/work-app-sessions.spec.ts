// The Sessions view in the real window: the live conversation's messages,
// Undo last turn and Redo, Export as Markdown and as a page, rename, search
// (names and words, marked), Rewind to before a message (files and
// conversation back, the message back in the box), Fork, Open a saved
// conversation again (resume) and Delete, each checked where it lands: the
// project's files, the saved conversations and the sessions running.

import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { idle, shot, turn } from "./work-lib.ts";

const script: Script = {
  models: [{ id: "fake-model", context: 131072, loaded: true }],
  turns: [
    { name: "alpha", match: { user: "(?i)write alpha" }, reply: [{ tool: "write_file", args: { file_path: "alpha.txt", content: "alpha\n" } }] },
    { name: "beta", match: { user: "(?i)write beta" }, reply: [{ tool: "write_file", args: { file_path: "beta.txt", content: "beta\n" } }] },
    { name: "gamma", match: { user: "(?i)write gamma" }, reply: [{ tool: "write_file", args: { file_path: "gamma.txt", content: "gamma\n" } }] },
    { name: "after", match: { after: "tool" }, reply: [{ text: "Wrote it: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

interface Conversation {
  path: string;
  title: string;
  turns: number;
  session?: string;
  fork?: boolean;
}

/** The project's saved conversations, as the backend lists them. */
async function saved(app: App): Promise<Conversation[]> {
  return (await app.call<Conversation[]>("Conversations", app.home.project)) ?? [];
}

/** The Sessions view, opened with Ctrl H. */
async function sessionsView(app: App) {
  await app.page.keyboard.press("Control+h");
  const view = app.page.getByRole("region", { name: "Sessions" });
  await expect(view).toBeVisible();
  return view;
}

test("sessions: the timeline, undo and redo, export, rename and search", async ({ launch }) => {
  const app = await launch({ script, git: true, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const project = app.home.project;

  await turn(app, id, "first: write alpha");
  await turn(app, id, "second: write beta");
  expect(existsSync(join(project, "beta.txt"))).toBe(true);

  // The live conversation, its two messages oldest first (the Sessions
  // board: "Your messages · 2 · oldest first"), each with when it was sent.
  const view = await sessionsView(app);
  await expect(view.locator(".count")).toHaveText("1 session in project");
  const detail = view.getByRole("main", { name: "The session" });
  await expect(detail.locator(".dmeta")).toContainText("2 turns");
  await expect(detail.locator(".dmeta")).toContainText("open now");
  await expect(detail.locator(".mhead")).toHaveText(/Your messages\s*2 · oldest first/);
  // the row says the files it changed too (spec 8e: "… · 6 turns · 3 files")
  await expect(view.getByRole("option").first().locator(".rmeta")).toContainText("2 turns · 2 files");
  const timeline = detail.getByRole("list", { name: "Your messages" });
  await expect(timeline.locator("li .mtext")).toHaveText(["first: write alpha", "second: write beta"]);
  await expect(timeline.locator("li .when")).toHaveText([/^\d\d:\d\d$/, /^\d\d:\d\d$/]);
  await shot(app, "work-sessions-01-timeline");

  // Undo last turn and Redo, from the view: beta.txt goes and comes back.
  await detail.getByRole("button", { name: "Undo last turn" }).click();
  await expect.poll(() => existsSync(join(project, "beta.txt"))).toBe(false);
  expect(existsSync(join(project, "alpha.txt"))).toBe(true);
  await detail.getByRole("button", { name: "Redo" }).click();
  await expect.poll(() => existsSync(join(project, "beta.txt"))).toBe(true);

  // Export as Markdown, then as a web page: both files in the project, with what was said.
  await detail.getByRole("button", { name: /^Export/ }).click();
  const menu = page.getByRole("menu", { name: "Export" });
  await expect(menu).toBeVisible();
  await shot(app, "work-sessions-02-export-menu");
  await menu.getByRole("menuitem", { name: /As Markdown/ }).click();
  await app.waitForText("Saved as Markdown in the project's folder");
  await expect.poll(() => readdirSync(project).some((f) => /^kyro-session-.*\.md$/.test(f))).toBe(true);
  const mdFile = readdirSync(project).find((f) => /^kyro-session-.*\.md$/.test(f))!;
  const mdText = readFileSync(join(project, mdFile), "utf8");
  expect(mdText).toContain("first: write alpha");
  expect(mdText).toContain("second: write beta");
  await detail.getByRole("button", { name: /^Export/ }).click();
  await menu.getByRole("menuitem", { name: /As a web page/ }).click();
  await app.waitForText("Saved as a web page in the project's folder");
  await expect.poll(() => readdirSync(project).some((f) => /^kyro-session-.*\.html$/.test(f))).toBe(true);
  const htmlText = readFileSync(join(project, readdirSync(project).find((f) => /^kyro-session-.*\.html$/.test(f))!), "utf8");
  expect(htmlText).toMatch(/^<!doctype html>/i);
  expect(htmlText).toContain("second: write beta");

  // Rename: the pen, a new name, Enter; the saved conversation has it.
  const before = (await saved(app))[0];
  await view.getByRole("button", { name: `Rename “${before.title}”` }).click();
  const field = view.getByRole("textbox", { name: "Name" });
  await expect(field).toBeFocused();
  await field.fill("Alpha and beta work");
  await shot(app, "work-sessions-03-rename");
  await field.press("Enter");
  await app.waitForText("Named it “Alpha and beta work”");
  await expect(view.getByRole("option", { name: /Alpha and beta work/ })).toBeVisible();
  // said once: the field going away after Enter does not name it again
  await expect(page.getByText("Named it “Alpha and beta work”")).toHaveCount(1);
  await expect.poll(async () => (await saved(app)).find((c) => c.path === before.path)?.title).toBe("Alpha and beta work");
  await expect(detail.getByRole("heading", { level: 2 })).toHaveText("Alpha and beta work");

  // Search: by a word said in it (marked), then nothing.
  const search = view.getByRole("searchbox");
  await search.fill("alpha");
  await expect(view.locator(".count")).toHaveText("1 session in project matches “alpha”");
  await expect(view.locator(".rtitle mark").first()).toHaveText(/alpha/i);
  await shot(app, "work-sessions-04-search");
  await search.fill("zebra crossing");
  await expect(view.locator(".count")).toHaveText("0 sessions in project match “zebra crossing”");
  await expect(view).toContainText("No session matches.");
  await search.press("Escape");
  await expect(search).toHaveValue("");
  await expect(view.locator(".count")).toHaveText("1 session in project");
  await page.keyboard.press("Escape");
  await expect(view).toBeHidden();
});

test("sessions: rewind to before a message, fork, open a saved one again and delete one", async ({ launch }) => {
  const app = await launch({ script, git: true, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const project = app.home.project;

  await turn(app, id, "first: write alpha");
  await turn(app, id, "second: write beta");
  await turn(app, id, "third: write gamma");
  const original = (await app.sessions())[0].conversation;

  // Rewind to before the third message: files and conversation.
  let view = await sessionsView(app);
  const detail = view.getByRole("main", { name: "The session" });
  const third = detail.locator("li").filter({ hasText: "third: write gamma" });
  await third.getByRole("button", { name: "Rewind to before" }).click();
  const dlg = page.getByRole("dialog", { name: /What goes back|rewind/i });
  await expect(dlg).toBeVisible();
  await expect(dlg).toContainText("Rewind · step 2 of 2");
  // spec 8e: the five choices, and when it was sent and how far it goes back
  await expect(dlg.getByRole("radio")).toHaveCount(5);
  await expect(dlg.getByText("Conversation, keeping a note", { exact: true })).toBeVisible();
  await expect(dlg.locator(".sent")).toHaveText(/^Sent at \d\d:\d\d · goes back 1 turn · its files can change back$/);
  await dlg.getByText("Files and conversation", { exact: true }).click();
  await shot(app, "work-sessions-05-rewind-step-2");
  await dlg.getByRole("button", { name: "Rewind" }).click();
  await expect(dlg).toBeHidden();
  await expect.poll(() => existsSync(join(project, "gamma.txt"))).toBe(false);
  expect(existsSync(join(project, "beta.txt"))).toBe(true);
  // The conversation goes back: the third message leaves it and comes back to the box.
  await expect(app.composer()).toHaveValue("third: write gamma");
  await expect.poll(async () => (await app.transcript(id)).items.filter((it) => it.kind === "user_message").map((it) => it.fields.text)).toEqual(["first: write alpha", "second: write beta"]);
  await shot(app, "work-sessions-06-rewound");
  await app.composer().fill("");

  // Fork all of it: the session goes on in a copy; the original is kept, saved.
  view = await sessionsView(app);
  await detail.getByRole("button", { name: "Fork…" }).click();
  const fork = page.getByRole("dialog");
  await expect(fork).toContainText("Fork");
  const options = fork.getByRole("radio");
  await expect(options.first()).toBeVisible();
  await fork.getByText("All of it").click();
  await shot(app, "work-sessions-07-fork");
  await fork.getByRole("button", { name: "Fork", exact: true }).click();
  await expect(fork).toBeHidden();
  await expect.poll(async () => (await app.sessions())[0].conversation).not.toBe(original);
  const forked = (await app.sessions())[0].conversation;
  await expect.poll(async () => (await saved(app)).map((c) => c.path).sort()).toEqual([forked, original].sort());
  expect((await saved(app)).find((c) => c.path === forked)?.fork).toBe(true);
  // the rail tells the fork from the session it came from, as the list does
  await expect(page.getByRole("navigation", { name: "Projects and sessions" }).locator(".stitle").filter({ hasText: "(fork)" })).toHaveCount(1);

  // Open the original again (resume): a second session on it, with its messages.
  view = await sessionsView(app);
  await expect(view.locator(".count")).toHaveText("2 sessions in project");
  await expect(view.getByRole("option", { name: /fork/ })).toHaveCount(1);
  const originalRow = view.getByRole("option").filter({ hasNotText: "fork" });
  await originalRow.click();
  await expect(detail.locator(".dmeta")).not.toContainText("open now");
  // The saved one says what it holds after the rewind: two messages, two turns, each sent at its time.
  const savedTimeline = detail.getByRole("list", { name: "Your messages" });
  await expect(savedTimeline.locator(".mtext")).toHaveText(["first: write alpha", "second: write beta"]);
  await expect(savedTimeline.locator(".when")).toHaveText([/^\d\d:\d\d$/, /^\d\d:\d\d$/]);
  await expect(detail.locator(".dmeta")).toContainText("2 turns");
  await expect(originalRow).toContainText("2 turns");
  await shot(app, "work-sessions-08-saved-one");
  await detail.getByRole("button", { name: "Open", exact: true }).click();
  await expect(view).toBeHidden();
  await expect.poll(async () => (await app.sessions()).map((s) => s.conversation)).toContain(original);
  const resumed = (await app.sessions()).find((s) => s.conversation === original)!;
  await app.waitReady();
  await idle(app, resumed.id);
  await app.waitForText("second: write beta");

  // Delete: one open in a session is refused; once its session went on to a new one (/new), it is deleted.
  view = await sessionsView(app);
  await view.getByRole("option").filter({ hasNotText: "fork" }).click();
  const del = detail.getByRole("button", { name: "Delete" });
  await expect(del).toHaveAttribute("aria-disabled", "true");
  await expect(del).toHaveAttribute("title", "It is open in a session: close it first");
  await page.keyboard.press("Delete");
  await app.waitForText("It is open in a session");
  expect(existsSync(original)).toBe(true);
  await page.keyboard.press("Escape");
  await app.command(resumed.id, { type: "run_command", name: "new" });
  await expect.poll(async () => (await app.sessions()).find((s) => s.id === resumed.id)?.conversation).not.toBe(original);
  view = await sessionsView(app);
  await view.getByRole("option").filter({ hasNotText: "fork" }).filter({ hasText: "2 turns" }).click();
  await expect(detail.locator(".dmeta")).not.toContainText("open now");
  await detail.getByRole("button", { name: "Delete" }).click();
  const ask = page.getByRole("dialog", { name: /^Delete “/ });
  await expect(ask).toBeVisible();
  await expect(ask).toContainText("It cannot be opened again.");
  await shot(app, "work-sessions-09-delete");
  await ask.getByRole("button", { name: "Delete it" }).click();
  await app.waitForText(/Deleted “/);
  await expect.poll(async () => (await saved(app)).some((c) => c.path === original)).toBe(false);
  expect(existsSync(original)).toBe(false);
  expect(existsSync(forked)).toBe(true);
});

test("sessions: fork from before a message, which comes back to the box to change", async ({ launch }) => {
  const app = await launch({ script, git: true, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await turn(app, id, "first: write alpha");
  await turn(app, id, "second: write beta");
  const original = (await app.sessions())[0].conversation;

  const view = await sessionsView(app);
  const detail = view.getByRole("main", { name: "The session" });
  await detail.locator("li").filter({ hasText: "second: write beta" }).getByRole("button", { name: "Fork from here" }).click();
  const fork = page.getByRole("dialog");
  await expect(fork).toContainText("Fork");
  // The row's message is chosen: the fork starts before it.
  // the message quoted, as the Dialogs board has it: Before “Add a dark mode toggle…”
  await expect(fork.getByRole("radio", { name: /Before “second: write beta”/ })).toBeChecked();
  // a choice the window's own dialog answers is not Kyro needing you
  await expect(page.locator(".titlebar")).not.toContainText("Needs you");
  await shot(app, "work-sessions-10-fork-from-here");
  await fork.getByRole("button", { name: "Fork", exact: true }).click();
  await expect(fork).toBeHidden();

  // The session goes on in the fork, with the message back in the box; the original is kept.
  await expect(app.composer()).toHaveValue("second: write beta");
  await expect.poll(async () => (await app.sessions())[0].conversation).not.toBe(original);
  await expect.poll(async () => (await saved(app)).length).toBe(2);
  expect(existsSync(original)).toBe(true);
  expect(existsSync(join(app.home.project, "beta.txt"))).toBe(true); // the files are not touched
});
