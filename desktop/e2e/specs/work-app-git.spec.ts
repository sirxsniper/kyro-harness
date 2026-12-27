// A git commit in the real window: the model changes a file (Git: 1 file
// not committed in the right panel, the Changes view's Not committed), the
// turn suggests "commit the changes", Tab takes it into the box, the model
// commits with a command the user allows on its card, and the window shows
// the folder clean, as git itself says.

import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { pick, rightTab, shot, turn, turnsEnded } from "./work-lib.ts";

const script: Script = {
  models: [{ id: "fake-model", context: 131072, loaded: true }],
  turns: [
    { name: "change", match: { user: "(?i)change the greeting" }, reply: [{ tool: "edit", args: { file_path: "hello.txt", old_string: "Hello", new_string: "Hello there" } }] },
    { name: "after-edit", match: { tool: "edit" }, reply: [{ text: "Changed the greeting.\n<next>commit the changes</next>" }] },
    { name: "commit", match: { user: "(?i)^commit the changes" }, reply: [{ text: "Committing." }, { tool: "run_shell_command", args: { command: 'git add -A && git commit -q -m "Change the greeting"' } }] },
    { name: "after-commit", match: { tool: "run_shell_command" }, reply: [{ text: "Committed: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

const git = (dir: string, ...args: string[]) => execFileSync("git", args, { cwd: dir, encoding: "utf8", env: { ...process.env, GIT_CONFIG_NOSYSTEM: "1" } }).trim();

test("git commit: not committed, the suggestion, the commit allowed on its card, then clean", async ({ launch }) => {
  const app = await launch({
    script,
    git: true,
    files: { "hello.txt": "Hello\n" },
    settings: { mode: "ask" },
    // The commit needs a name: the project's own git config, as a user's would be.
    env: { GIT_AUTHOR_NAME: "Kyro Test", GIT_AUTHOR_EMAIL: "test@example.invalid", GIT_COMMITTER_NAME: "Kyro Test", GIT_COMMITTER_EMAIL: "test@example.invalid" },
  });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const project = app.home.project;

  // The change, allowed on its card: one file not committed.
  await turn(app, id, "change the greeting");
  expect(readFileSync(join(project, "hello.txt"), "utf8")).toBe("Hello there\n");
  expect(git(project, "status", "--porcelain")).toBe("M hello.txt");
  const panel = await rightTab(app, "Changes");
  await expect(panel.locator(".gitline")).toContainText("main");
  await expect(panel.locator(".gitline")).toContainText("1 file not committed");
  await expect(page.locator("footer").getByRole("button", { name: "main" })).toBeVisible();
  await page.keyboard.press("Control+d");
  const view = page.getByRole("region", { name: "Changes" });
  await view.getByRole("tab", { name: "Not committed" }).click();
  await expect(view.getByRole("listbox", { name: "Files" }).getByRole("option")).toHaveCount(1);
  await expect(view.getByRole("listbox", { name: "Files" }).getByRole("option", { name: /hello\.txt/ })).toBeVisible();
  await page.keyboard.press("Escape");
  await shot(app, "work-git-01-not-committed");

  // The suggestion: greyed in the empty box, Tab writes it in.
  const box = app.composer();
  await expect(box).toHaveAttribute("placeholder", /commit the changes/);
  await box.focus();
  await page.keyboard.press("Tab");
  await expect(box).toHaveValue("commit the changes");
  await shot(app, "work-git-02-suggestion");

  // The commit: its card asks to run the command; Yes runs it.
  const before = await turnsEnded(app, id);
  await box.press("Enter");
  await app.waitForText(/run this command/i);
  const card = await app.waitForItem(id, (it) => it.kind === "permission" && !it.fields.resolved, "the commit's card");
  expect(String(card.fields.summary)).toContain("git commit");
  await shot(app, "work-git-03-commit-card");
  await pick(page, 1);
  await expect.poll(async () => (await app.transcript(id)).items.filter((it) => it.kind === "turn_end").length, { timeout: 30_000 }).toBeGreaterThan(before);

  // git says it: the commit is there, the folder clean; the window says so too.
  expect(git(project, "log", "-1", "--format=%s")).toBe("Change the greeting");
  expect(git(project, "status", "--porcelain")).toBe("");
  expect(git(project, "show", "--stat", "--format=", "HEAD")).toContain("hello.txt");
  await expect(panel.locator(".gitline")).toContainText("clean", { timeout: 20_000 });
  await page.keyboard.press("Control+d");
  await view.getByRole("tab", { name: "Not committed" }).click();
  await expect(view.locator("main")).toContainText("Nothing is waiting to be committed.");
  await expect(view.locator(".gitline")).toContainText("clean");
  await shot(app, "work-git-04-clean");
  await page.keyboard.press("Escape");
});
