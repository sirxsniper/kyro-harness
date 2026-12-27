// The Changes view in the real window, after two turns that change files in
// a git project: every scope (this turn, an earlier turn, this session, not
// committed) by tab and by key, the letters and counts, word highlights in
// a changed line, previous / next change, Copy as patch (a patch git takes)
// and Undo this turn with its Redo, checked on disk.

import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, writeFileSync, existsSync } from "node:fs";
import { join } from "node:path";
import { test, expect } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { runDir } from "../lib/env.ts";
import { catchCalls, rightTab, shot, turn, waitCaught, forgetCaught } from "./work-lib.ts";

const app0 = ["// The app.", "const greeting = 'hello world';", "const count = 1;", "", "function main() {", "  console.log(greeting, count);", "}", "", "main();", "const tail = 'end';", ""].join("\n");
const notes0 = "# Notes\n\nThe first note.\nThe second note.\n";

const files = { "app.js": app0, "notes.md": notes0, "old.txt": "to be removed\n" };

const script: Script = {
  models: [{ id: "fake-model", context: 131072, loaded: true }],
  turns: [
    {
      name: "app",
      match: { user: "(?i)change the app" },
      reply: [
        { tool: "edit", args: { file_path: "app.js", old_string: "const greeting = 'hello world';", new_string: "const greeting = 'hello there';" } },
        { tool: "edit", args: { file_path: "app.js", old_string: "const tail = 'end';", new_string: "const tail = 'the end';" } },
        { tool: "write_file", args: { file_path: "new.txt", content: "a new file\nwith two lines\n" } },
      ],
    },
    {
      name: "notes",
      match: { user: "(?i)change the notes" },
      reply: [
        { tool: "edit", args: { file_path: "notes.md", old_string: "The second note.", new_string: "The second note, longer now." } },
        { tool: "run_shell_command", args: { command: "rm old.txt" } },
      ],
    },
    { name: "after", match: { after: "tool" }, reply: [{ text: "Done." }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

const git = (dir: string, ...args: string[]) =>
  execFileSync("git", ["-c", "user.name=Kyro Test", "-c", "user.email=test@example.invalid", ...args], { cwd: dir, encoding: "utf8", env: { ...process.env, GIT_CONFIG_NOSYSTEM: "1" } });

test("changes: every scope, letters and counts, word highlights, previous and next, copy as patch, undo and redo the turn", async ({ launch }) => {
  const app = await launch({ script, files, git: true, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const project = app.home.project;
  await catchCalls(app, ["ClipboardWrite", "OpenPath"]);

  // Turn 1: two edits in app.js and a new file.
  await turn(app, id, "change the app please");
  expect(readFileSync(join(project, "app.js"), "utf8")).toContain("hello there");
  expect(existsSync(join(project, "new.txt"))).toBe(true);

  // The right panel's Changes tab, before any Changes view: each file with its letter and counts.
  const tab = await rightTab(app, "Changes");
  const tabFile = (name: RegExp) => tab.getByRole("button", { name });
  await expect(tabFile(/new\.txt/).locator(".letter")).toHaveText("A");
  await expect(tabFile(/app\.js/).locator(".letter")).toHaveText("M");
  await expect(tabFile(/app\.js/)).toContainText("+2");
  await shot(app, "work-changes-00-panel-tab");

  // This turn: app.js (M, two changes) and new.txt (A).
  await page.keyboard.press("Control+d");
  const view = page.getByRole("region", { name: "Changes" });
  const list = view.getByRole("listbox", { name: "Files" });
  await expect(view.getByRole("tab", { name: "This turn" })).toHaveAttribute("aria-selected", "true");
  await expect(list.getByRole("option")).toHaveCount(2);
  const appRow = list.getByRole("option", { name: /app\.js/ });
  await expect(appRow.locator(".letter")).toHaveText("M");
  await expect(appRow).toContainText("+2");
  await expect(appRow).toContainText("−2");
  await expect(list.getByRole("option", { name: /new\.txt/ }).locator(".letter")).toHaveText("A");
  await expect(view.locator(".summary")).toContainText("2 files");
  await appRow.click();
  const pane = view.getByRole("main", { name: "The change" });
  await expect(pane.locator(".fh")).toContainText("2 changes");
  // Word highlights: only the words that changed are marked.
  const hunk1 = pane.locator("section.hunk").first();
  await expect(hunk1.locator(".dl.rem mark")).toHaveText(["world"]);
  await expect(hunk1.locator(".dl.add mark")).toHaveText(["there"]);
  await expect(hunk1.locator(".dl.rem")).toContainText("const greeting = 'hello world';");
  await expect(pane.locator("section.hunk").nth(1).locator(".dl.add mark")).toHaveText(["the "]);
  await shot(app, "work-changes-01-this-turn-word-highlights");

  // Previous / next change, by button and key: the current change moves, then on to the next file.
  await expect(hunk1.locator(".hh")).toHaveAttribute("aria-current", "true");
  await pane.getByRole("button", { name: /Next change/ }).click();
  await expect(pane.locator("section.hunk").nth(1).locator(".hh")).toHaveAttribute("aria-current", "true");
  await page.keyboard.press("p");
  await expect(hunk1.locator(".hh")).toHaveAttribute("aria-current", "true");
  await page.keyboard.press("n");
  await page.keyboard.press("n");
  await expect(list.getByRole("option", { name: /new\.txt/ })).toHaveAttribute("aria-selected", "true");
  await expect(pane.locator(".dl.new")).toHaveCount(2);
  await page.keyboard.press("ArrowLeft");
  await expect(appRow).toHaveAttribute("aria-selected", "true");
  // Open in editor names the file and the change's line.
  await pane.getByRole("button", { name: "Open in editor" }).click();
  const opened = await waitCaught(app, "OpenPath");
  expect(opened.path).toBe("app.js");
  expect(opened.how).toBe("editor");
  expect(opened.line).toBe(2);
  await page.keyboard.press("Escape");

  // Turn 2: the notes edited and old.txt removed by a command.
  await turn(app, id, "change the notes too");
  expect(existsSync(join(project, "old.txt"))).toBe(false);
  await page.keyboard.press("Control+d");
  await expect(list.getByRole("option")).toHaveCount(2);
  await expect(list.getByRole("option", { name: /notes\.md/ }).locator(".letter")).toHaveText("M");
  await expect(list.getByRole("option", { name: /old\.txt/ }).locator(".letter")).toHaveText("D");
  // Prose wraps; its changed words are marked.
  await list.getByRole("option", { name: /notes\.md/ }).click();
  await expect(pane.locator(".dl.add mark")).toContainText([", longer now"]);
  await shot(app, "work-changes-02-this-turn-deleted");

  // An earlier turn, from the menu: the first turn's files and its message.
  await view.getByRole("tab", { name: /Earlier turn/ }).click();
  const menu = page.getByRole("menu", { name: "Which turn's changes?" });
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem")).toHaveCount(2);
  await shot(app, "work-changes-03-earlier-menu");
  await menu.getByRole("menuitem", { name: /change the app please/ }).click();
  await expect(view.getByRole("tab", { name: /Earlier turn/ })).toHaveAttribute("aria-selected", "true");
  await expect(view.locator(".turnline")).toContainText("change the app please");
  await expect(list.getByRole("option")).toHaveCount(2);
  await expect(list.getByRole("option", { name: /app\.js/ })).toBeVisible();
  await expect(view.getByRole("button", { name: "Undo this turn" })).toHaveCount(0);

  // This session (S): every file the session changed.
  await page.keyboard.press("s");
  await expect(view.getByRole("tab", { name: "This session" })).toHaveAttribute("aria-selected", "true");
  await expect(list.getByRole("option")).toHaveCount(4);
  await expect(view.locator(".summary")).toContainText("4 files");
  await shot(app, "work-changes-04-session");

  // Not committed (U): what git has against the last commit.
  await page.keyboard.press("u");
  await expect(view.getByRole("tab", { name: "Not committed" })).toHaveAttribute("aria-selected", "true");
  await expect(list.getByRole("option")).toHaveCount(4);
  await expect(list.getByRole("option", { name: /old\.txt/ }).locator(".letter")).toHaveText("D");
  await expect(view.locator(".gitline")).toContainText("main");
  await expect(view.locator(".gitline")).toContainText("4 files not committed");
  await shot(app, "work-changes-05-not-committed");

  // Copy as patch: the whole session's change, as a patch git applies to the last commit.
  await page.keyboard.press("s");
  await expect(view.getByRole("tab", { name: "This session" })).toHaveAttribute("aria-selected", "true");
  await forgetCaught(app);
  await view.getByRole("button", { name: "Copy as patch" }).click();
  const patch: string = await waitCaught(app, "ClipboardWrite");
  await app.waitForText("Copied the patch");
  expect(patch).toContain("diff --git a/app.js b/app.js");
  expect(patch).toContain("-const greeting = 'hello world';");
  expect(patch).toContain("+const greeting = 'hello there';");
  expect(patch).toContain("--- /dev/null\n+++ b/new.txt");
  expect(patch).toContain("deleted file mode");
  const clone = mkdtempSync(join(runDir(), "patch-"));
  git(clone, "clone", "-q", project, ".");
  git(clone, "checkout", "-q", "HEAD~0");
  writeFileSync(join(clone, "session.patch"), patch);
  git(clone, "apply", "session.patch");
  for (const f of ["app.js", "notes.md", "new.txt"]) expect(readFileSync(join(clone, f), "utf8").replace(/\r\n/g, "\n")).toBe(readFileSync(join(project, f), "utf8").replace(/\r\n/g, "\n"));
  expect(existsSync(join(clone, "old.txt"))).toBe(false);

  // Undo this turn (T, then the button): the notes and old.txt come back; Redo takes it back.
  await page.keyboard.press("t");
  await expect(view.getByRole("tab", { name: "This turn" })).toHaveAttribute("aria-selected", "true");
  await view.getByRole("button", { name: "Undo this turn" }).click();
  await app.waitForText("Restored the last turn's files");
  await expect.poll(() => readFileSync(join(project, "notes.md"), "utf8")).toBe(notes0);
  expect(existsSync(join(project, "old.txt"))).toBe(true);
  expect(readFileSync(join(project, "app.js"), "utf8")).toContain("hello there"); // the first turn stays
  // The turn shown is undone now: the head says so, its button puts it back,
  // and no second "Undo this turn" is offered (it would take back the first turn's app.js).
  await expect(view.locator(".turnline")).toContainText("undone");
  await expect(view.getByRole("button", { name: "Redo this turn" })).toBeEnabled();
  await expect(view.getByRole("button", { name: "Undo this turn" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Redo", exact: true })).toBeVisible();
  await shot(app, "work-changes-06-undone");
  await view.getByRole("button", { name: "Redo this turn" }).click();
  await app.waitForText("Put back the turn's files");
  await expect.poll(() => readFileSync(join(project, "notes.md"), "utf8")).toContain("longer now");
  expect(existsSync(join(project, "old.txt"))).toBe(false);
  expect(readFileSync(join(project, "app.js"), "utf8")).toContain("hello there");
  await expect(view.getByRole("button", { name: "Undo this turn" })).toBeEnabled();

  // Read again (R) shows the turn's files again; Esc goes back.
  await page.keyboard.press("r");
  await expect(list.getByRole("option")).toHaveCount(2);
  await page.keyboard.press("Escape");
  await expect(view).toBeHidden();
  await expect(app.composer()).toBeVisible();
});
