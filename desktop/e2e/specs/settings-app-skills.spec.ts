// Settings › Skills in the real window (SPEC 10.4), against local git
// repositories made in the run folder (makeSkillRepo: never ~, never the
// network) and the fake model server: a collection pasted, its pick list
// (ask.multi) with two ticked (where they are from above the rows; the
// pick is the question), installed with its source and commit shown (a
// pasted git repository records the commit it is at); a skill switched off
// (aria-checked false, skills_disabled in the settings, the next new
// conversation's request without it in # Skills) and on again; a commit
// pushed to the repository, Update showing the change and its yes; the
// bundle removed with the inline confirm, which names the fake Kyro Code
// home's folder it is in (the e2e homes share: KYRO_HOME is set) and says
// Kyro Code loses it too, and it is gone from there; a Claude plugin with
// a hook and an MCP server, asked about with its programs offered off,
// installed off, "Turn on…" naming the hook command, Kyro Code's
// plugin.json not rewritten by the switch; a link Kyro cannot read (E1);
// and "Found on this computer" listing a fake Kyro Code home's skills,
// imported into Kyro Desktop's own folder. The core's own code answers
// every request (--desktop-tool skill), each answer carrying its
// question's id.
//
// Not run where the owner works: it opens the window (SPEC 10.4, e2e.ps1
// -Grep "settings-app-skills").

import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { test, expect } from "../lib/fixtures.ts";
import { commitSkillRepo, makeSkillRepo, skillFile } from "../lib/home.ts";
import { openSettings, readJSON, settingsFile, shot, waitSettings } from "./settings-lib.ts";

const script = { models: [{ id: "fake-model", context: 131072, loaded: true }], default: { reply: [{ text: "Fake reply to: {{user}}" }] } };

const group = (sec: Locator, page: Page, name: string) => sec.locator(".group").filter({ has: page.getByRole("heading", { name, exact: true }) });
const sw = (scope: Locator, name: string) => scope.getByRole("switch", { name, exact: true });

/** The system prompt of the fake server's last chat request. */
async function lastSystem(app: { fake?: { chats(): Promise<{ system?: string }[]> } }): Promise<string> {
  const chats = await app.fake!.chats();
  return chats.at(-1)?.system ?? "";
}

test("skills from a local repository: the pick list, a switch, an update, remove; a plugin's programs; E1", async ({ launch }) => {
  // a fake Kyro Code home that Kyro Code made (its settings.json): Kyro Desktop shares its imports
  const app = await launch({ script, kyroCode: { "settings.json": "{}\n" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const repo = makeSkillRepo(join(app.home.root, "kd-skills"), {
    "skills/kd-alpha/SKILL.md": skillFile("kd-alpha", "Alpha checks the E2E import."),
    "skills/kd-beta/SKILL.md": skillFile("kd-beta", "Beta is left out of the pick."),
    "skills/kd-gamma/SKILL.md": skillFile("kd-gamma", "Gamma checks the update."),
  });
  const plugin = makeSkillRepo(join(app.home.root, "kd-guard"), {
    ".claude-plugin/plugin.json": JSON.stringify({ name: "kd-guard", version: "1.0.0", description: "A Claude Code plugin with a hook and a server." }, null, 2),
    "hooks/hooks.json": JSON.stringify({ hooks: { PreToolUse: [{ matcher: "Write|Edit", hooks: [{ type: "command", command: "echo kd-guard-hook-ran" }] }] } }, null, 2),
    ".mcp.json": JSON.stringify({ mcpServers: { "kd-guard-server": { command: "kd-guard-server", args: ["--stdio"] } } }, null, 2),
    "skills/kd-guard-rules/SKILL.md": skillFile("kd-guard-rules", "Rules the guard keeps."),
  });

  const sec = await openSettings(app, "skills", "Skills");
  const add = group(sec, page, "Add from a link");
  const yours = group(sec, page, "Your skills");
  const field = add.getByLabel("Link, folder, or claude:/pi:/dsh: and a name");

  // the collection: its pick list, two ticked
  await field.fill(repo);
  await add.getByRole("button", { name: "Add", exact: true }).click();
  const pick = page.getByRole("dialog", { name: /^Which of/ });
  await expect(pick).toBeVisible({ timeout: 60_000 });
  await expect(pick).toContainText("Alpha checks the E2E import.");
  await expect(pick).toContainText("The skills you tick are installed at once");
  await expect(pick).toContainText(/From .*kd-skills \([0-9a-f]{7}/);
  await pick.getByText("kd-alpha", { exact: true }).click();
  await pick.getByText("kd-gamma", { exact: true }).click();
  await shot(app, "skills-pick");
  await pick.getByRole("button", { name: /^Install/ }).click();
  // a pick of skills that only add instructions is the question: installed at once (else its review comes next)
  const review = page.getByRole("dialog", { name: /^Install/ });
  if (await review.isVisible({ timeout: 3_000 }).catch(() => false)) await review.getByRole("button", { name: "Install", exact: true }).click();
  await expect(sw(yours, "kd-alpha")).toHaveAttribute("aria-checked", "true", { timeout: 60_000 });
  await expect(sw(yours, "kd-gamma")).toBeVisible();
  await expect(sw(yours, "kd-beta")).toHaveCount(0);
  const bundle = yours.locator(".item.bundle").filter({ has: page.locator(".item-name", { hasText: /kd-skills/ }) });
  await expect(bundle).toContainText(/kd-skills/);
  // a pasted git repository records the commit it is at
  await expect(bundle).toContainText(/ · [0-9a-f]{7} · skills from a collection · shared with Kyro Code/);
  await shot(app, "skills-installed");

  // off: the settings say so, and the next new conversation's # Skills leaves it out
  await sw(yours, "kd-alpha").click();
  await expect(sw(yours, "kd-alpha")).toHaveAttribute("aria-checked", "false");
  await waitSettings(app, (s) => (s.skills_disabled ?? []).includes("kd-alpha"), "kd-alpha in skills_disabled");
  await page.keyboard.press("Escape");
  await app.command(id, { type: "run_command", name: "new" });
  await app.sendMessage("hello after the switch");
  await app.waitForText("Fake reply to: hello after the switch");
  const system = await lastSystem(app);
  expect(system).toContain("kd-gamma");
  expect(system).not.toContain("kd-alpha");
  // on again
  const again = await openSettings(app, "skills");
  await sw(group(again, page, "Your skills"), "kd-alpha").click();
  await waitSettings(app, (s) => !(s.skills_disabled ?? []).includes("kd-alpha"), "kd-alpha out of skills_disabled");

  // a commit upstream: Update shows the change and asks once
  commitSkillRepo(repo, { "skills/kd-gamma/SKILL.md": skillFile("kd-gamma", "Gamma checks the update, now changed.") }, "gamma changed");
  await bundle.getByRole("button", { name: "Update" }).click();
  const upd = page.getByRole("dialog", { name: /^Update/ });
  await expect(upd).toBeVisible({ timeout: 60_000 });
  await expect(upd).toContainText("kd-gamma");
  await expect(upd).toContainText(/[0-9a-f]{7} → [0-9a-f]{7}/);
  await shot(app, "skills-update");
  await upd.getByRole("button", { name: /^Update/ }).first().click();
  await expect(group(sec, page, "Your skills")).toContainText("Gamma checks the update, now changed.", { timeout: 60_000 });

  // remove: the inline confirm is the question; it names Kyro Code's folder (the e2e homes share) and says Kyro Code
  // loses it too, and it is gone from there
  const shared = join(app.home.user, ".kyro", "plugins", "kd-skills");
  expect(existsSync(shared)).toBe(true);
  await bundle.getByRole("button", { name: /^More for kd-skills/ }).click();
  await page.getByRole("menuitem", { name: /Remove/ }).click();
  await expect(bundle.getByRole("note")).toContainText("kd-skills is deleted.", { timeout: 30_000 });
  await expect(bundle.getByRole("note")).toContainText("Kyro Code loses it too");
  await shot(app, "skills-remove");
  await bundle.getByRole("group", { name: /^Remove/ }).getByRole("button", { name: "Remove it" }).click();
  await expect(sw(yours, "kd-alpha")).toHaveCount(0, { timeout: 60_000 });
  expect(existsSync(shared)).toBe(false);

  // a Claude plugin with programs: installed with them off, "Turn on…" names the hook command
  await field.fill(plugin);
  await add.getByRole("button", { name: "Add", exact: true }).click();
  const q = page.getByRole("dialog", { name: /^Install/ });
  await expect(q).toBeVisible({ timeout: 60_000 });
  await expect(q).toContainText("echo kd-guard-hook-ran");
  await expect(q).toContainText("kd-guard-server");
  await q.getByRole("button", { name: "Install, programs off" }).click();
  const guard = yours.locator(".item.bundle").filter({ hasText: "kd-guard" });
  await expect(guard).toContainText("Programs off", { timeout: 60_000 });
  await guard.getByRole("button", { name: "Turn on…" }).click();
  const prog = page.getByRole("dialog", { name: /hooks and MCP servers run\?/ });
  await expect(prog).toContainText("echo kd-guard-hook-ran");
  await shot(app, "skills-programs");
  const theirs = join(app.home.user, ".kyro", "plugins", "kd-guard", "plugin.json");
  const before = readFileSync(theirs, "utf8");
  // an import's hooks and servers are in its .kyro-import/programs.json (never plugin.json): Kyro Code's stays too
  const theirProgs = join(app.home.user, ".kyro", "plugins", "kd-guard", ".kyro-import", "programs.json");
  const progsBefore = readFileSync(theirProgs, "utf8");
  expect(before).not.toContain("kd-guard-hook-ran");
  await prog.getByRole("button", { name: "Turn them on" }).click();
  await expect(guard).toContainText("Programs on", { timeout: 30_000 });
  expect(readJSON(settingsFile(app))?.plugin_programs_on ?? []).toContain("kd-guard");
  // Kyro Desktop's own yes: Kyro Code's plugin.json and programs.json (its servers' on and off) are not rewritten
  expect(readFileSync(theirs, "utf8")).toBe(before);
  expect(readFileSync(theirProgs, "utf8")).toBe(progsBefore);

  // a link Kyro cannot read
  await field.fill("not a link at all");
  await add.getByRole("button", { name: "Add", exact: true }).click();
  await expect(add.getByRole("status")).toContainText("Kyro cannot tell what");
});

test("Found on this computer lists a fake Kyro Code home's skills, and Import copies one", async ({ launch }) => {
  const app = await launch({
    script,
    kyroCode: {
      "settings.json": "{}\n",
      "skills/kd-code-skill/SKILL.md": skillFile("kd-code-skill", "A skill of Kyro Code's own."),
    },
  });
  // The other apps' folders the cores look in are the test's (its user folder), never the real ~/.claude.
  const claude = join(app.home.user, ".claude", "skills", "kd-claude-skill");
  mkdirSync(claude, { recursive: true });
  writeFileSync(join(claude, "SKILL.md"), skillFile("kd-claude-skill", "A skill in the test's own .claude folder."));
  const page = app.page;
  const sec = await openSettings(app, "skills", "Skills");
  const found = group(sec, page, "Found on this computer");
  const code = found.locator(".item").filter({ hasText: "Kyro Code" });
  await expect(code).toContainText("kd-code-skill", { timeout: 60_000 });
  await expect(found.locator(".item").filter({ hasText: "Claude Code" })).toContainText("kd-claude-skill");
  await shot(app, "skills-found");
  await code.getByRole("button", { name: /^Import from/ }).click();
  const q = page.getByRole("dialog", { name: /^Install/ });
  await expect(q).toBeVisible({ timeout: 60_000 });
  await q.getByRole("button", { name: "Install", exact: true }).click();
  await expect(sw(group(sec, page, "Your skills"), "kd-code-skill")).toBeVisible({ timeout: 60_000 });
  // the fake Kyro Code home is only read: its skill stays where it was, and the copy is Kyro Desktop's own (never one
  // in Kyro Code's plugins beside the skill it has)
  expect(existsSync(join(app.home.user, ".kyro", "skills", "kd-code-skill", "SKILL.md"))).toBe(true);
  expect(readFileSync(join(app.home.user, ".kyro", "skills", "kd-code-skill", "SKILL.md"), "utf8")).toContain("A skill of Kyro Code's own.");
  expect(existsSync(join(app.home.user, ".kyro", "plugins"))).toBe(false);
  expect(existsSync(join(app.home.dir, "plugins", "kyro-kd-code-skill", "skills", "kd-code-skill", "SKILL.md"))).toBe(true);
});
