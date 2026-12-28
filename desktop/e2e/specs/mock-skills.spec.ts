// Settings › Skills against the mock (the frontend in the installed Edge,
// headless; the mock answers as the core's program does: mock/skills.ts):
// the lists grouped by where each skill is from with the prompt's budget,
// other apps' skills found on this computer, a skill switched off and on
// (role switch), a link added through its one question, a collection's
// pick list (where the skills are from above the rows; nothing ticked
// installs nothing), a source that changed after its question was answered
// (asked again with the engine's warning, then installed: each answer goes
// back with its question's id), a plugin's programs turned on through
// their question, Check for updates (one list whose button says Update,
// what each update changes above it), a bundle shared with Kyro Code
// removed with the inline confirm (which says what is deleted, and that
// Kyro Code loses it too), a plugin added in Extensions removed as
// Extensions does, other apps' skills imported with their own pick list as
// the one question, a link Kyro cannot read, the empty, loading and error
// looks, and a phone-narrow window with no sideways scroll; light and dark
// screenshots at 1440 and 390 px go to $KD_SHOTS.

import type { Locator } from "@playwright/test";
import { test, expect } from "../lib/fixtures.ts";
import { closeSettings as close, noSideScroll, openSection, send, shot, shotsDir, start } from "./settings-mock-lib.ts";

const sw = (sec: Locator, name: string) => sec.getByRole("switch", { name, exact: true });

for (const theme of ["dark", "light"] as const) {
  test(`Settings › Skills: lists, switches, add from a link, a pick list, a changed source, programs, remove (${theme})`, async ({ page, mockURL }, testInfo) => {
    const dir = shotsDir(testInfo.outputPath("skills"));
    const errors = await start(page, mockURL, theme);
    const sec = await openSection(page, "skills");
    await expect(sec.getByRole("heading", { level: 2 })).toHaveText("Skills");

    // the lists: by where each is from, imports by bundle; the budget; other apps' skills found here
    const yours = sec.locator(".group").filter({ has: page.getByRole("heading", { name: "Your skills" }) });
    for (const h of ["Installed from links", "Yours", "This project", "Plugins", "Other apps' folders", "Built into Kyro"]) await expect(yours.getByRole("heading", { name: h, exact: true })).toBeVisible();
    await expect(yours).toContainText(/Skills in the prompt: [\d.]+ KB of 32 KB/);
    await expect(yours.locator("[data-bundle=pdf]")).toContainText("github.com/anthropics/skills · skills/pdf · 719bc4d · one skill");
    await expect(yours.locator("[data-bundle=anthropic-skills]")).toContainText("skills from a collection");
    await expect(yours.locator("[data-bundle=hookify]")).toContainText("Programs off");
    await expect(yours).toContainText("off in Kyro Code");
    await expect(yours).toContainText("you start it");
    await expect(sw(yours, "xlsx")).toHaveAttribute("aria-checked", "false");
    const found = sec.locator(".group").filter({ has: page.getByRole("heading", { name: "Found on this computer" }) });
    await expect(found.locator(".item").filter({ hasText: "Claude Code" })).toContainText("3 skills");
    await expect(found.locator(".item").filter({ hasText: "DeepSeek Harness" })).toContainText("give its skills' git link");
    await shot(page, dir, `mock-skills-${theme}-1440`);

    // a skill off and on again: the switch, and the engine's words
    await sw(yours, "pdf").click();
    await expect(sw(yours, "pdf")).toHaveAttribute("aria-checked", "false");
    await expect(yours.getByRole("status")).toContainText("Turned the skill pdf off");
    await sw(yours, "pdf").click();
    await expect(sw(yours, "pdf")).toHaveAttribute("aria-checked", "true");

    // add from a link: one question with what it adds, then the row
    const add = sec.locator(".group").filter({ has: page.getByRole("heading", { name: "Add from a link" }) });
    const field = add.getByLabel("Link, folder, or claude:/pi:/dsh: and a name");
    await field.fill("https://github.com/anthropics/skills/tree/main/skills/canvas-design");
    await add.getByRole("button", { name: "Add", exact: true }).click();
    const q = page.getByRole("dialog", { name: "Install it?" });
    await expect(q).toBeVisible();
    await expect(q).toContainText("It adds instructions only; nothing in it runs by itself.");
    await expect(q).toContainText("Looking at github.com/anthropics/skills · skills/canvas-design");
    await shot(page, dir, `mock-skills-${theme}-question`);
    await q.getByRole("button", { name: "Install", exact: true }).click();
    await expect(q).toBeHidden();
    await expect(add.getByRole("status")).toContainText("Installed canvas-design");
    await expect(sw(yours, "canvas-design")).toHaveAttribute("aria-checked", "true");
    await expect(field).toHaveValue("");

    // a collection: its pick list (nothing ticked: Install off), two ticked
    await field.fill("https://github.com/anthropics/skills");
    await add.getByRole("button", { name: "Add", exact: true }).click();
    const pick = page.getByRole("dialog", { name: "Which of github.com/anthropics/skills?" });
    await expect(pick).toBeVisible();
    await expect(pick.getByRole("button", { name: /^Install/ })).toBeDisabled();
    // the pick list is the install question: where the skills are from, what ticking does, what each carries
    await expect(pick).toContainText("From github.com/anthropics/skills (main, 719bc4d");
    await expect(pick).toContainText("The skills you tick are installed at once");
    await expect(pick).toContainText("has scripts/ (2 files)");
    await expect(pick.getByRole("group", { name: "Skills to install" })).toBeVisible();
    await pick.getByText("pptx", { exact: true }).click();
    await pick.getByText("mcp-builder", { exact: true }).click();
    await expect(pick).toContainText("2 of 5 ticked");
    await shot(page, dir, `mock-skills-${theme}-pick`);
    await pick.getByRole("button", { name: "Install 2" }).click();
    await expect(pick).toBeHidden();
    await expect(add.getByRole("status")).toContainText("Installed pptx, mcp-builder");
    await expect(sw(yours, "pptx")).toBeVisible();
    await expect(sw(yours, "webapp-testing").first()).toBeVisible();
    // Cancel installs nothing
    await field.fill("https://github.com/anthropics/skills");
    await add.getByRole("button", { name: "Add", exact: true }).click();
    await expect(pick).toBeVisible();
    await pick.getByRole("button", { name: "Cancel" }).click();
    await expect(pick).toBeHidden();
    await expect(sw(yours, "docx")).toHaveCount(1);

    // a source that changed after its question was answered: asked again, with the engine's warning, then installed
    await field.fill("https://github.com/me/moving-skill");
    await add.getByRole("button", { name: "Add", exact: true }).click();
    await expect(q).toBeVisible();
    await q.getByRole("button", { name: "Install", exact: true }).click();
    await expect(q).toBeVisible();
    await expect(q).toContainText("What this would install changed since you were asked: look at it again.");
    await q.getByRole("button", { name: "Install", exact: true }).click();
    await expect(q).toBeHidden();
    await expect(add.getByRole("status")).toContainText("Installed moving-skill");

    // a link Kyro cannot read: the engine's words, nothing asked
    await field.fill("not a link at all");
    await add.getByRole("button", { name: "Add", exact: true }).click();
    await expect(add.getByRole("status")).toContainText(`Kyro cannot tell what "not a link at all" is.`);
    await expect(q).toBeHidden();

    // a plugin's programs: off until their question's yes, which names the hook commands
    const hookify = yours.locator("[data-bundle=hookify]");
    await hookify.getByRole("button", { name: "Turn on…" }).click();
    const prog = page.getByRole("dialog", { name: "Let hookify's hooks and MCP servers run?" });
    await expect(prog).toContainText("python3 ${CLAUDE_PLUGIN_ROOT}/hooks/pretooluse.py");
    await prog.getByRole("button", { name: "Turn them on" }).click();
    await expect(hookify).toContainText("Programs on");

    // a bundle turned off: its skills switch off with it
    await sw(hookify, "hookify, the whole bundle").click();
    await expect(sw(yours, "writing-rules")).toHaveAttribute("aria-checked", "false");
    await expect(sw(yours, "writing-rules")).toHaveAttribute("aria-disabled", "true");
    await sw(hookify, "hookify, the whole bundle").click();
    await expect(sw(yours, "writing-rules")).toHaveAttribute("aria-checked", "true");

    // Check for updates: the imports with updates in one list, its button Update, what each changes above it
    await yours.getByRole("button", { name: "Check for updates" }).click();
    const upd = page.getByRole("dialog", { name: "Update which?" });
    await expect(upd).toContainText("changed  skills/docx/SKILL.md");
    await expect(upd.getByRole("group", { name: "Imports to update" })).toBeVisible();
    await upd.getByText("All", { exact: true }).click();
    await expect(upd.getByRole("button", { name: "Update 2" })).toBeEnabled();
    await shot(page, dir, `mock-skills-${theme}-update`);
    await upd.getByRole("button", { name: "Update 2" }).click();
    await expect(upd).toBeHidden();
    await expect(yours.getByRole("status")).toContainText("Updated anthropic-skills (719bc4d → 9f2c1e0)");
    await expect(yours.locator("[data-bundle=anthropic-skills]")).toContainText("9f2c1e0");
    await yours.getByRole("button", { name: "Check for updates" }).click();
    await expect(yours.getByRole("status")).toContainText("anthropic-skills is up to date.");
    await expect(page.getByRole("dialog")).toHaveCount(0);

    // remove a bundle shared with Kyro Code: the inline confirm is the question, says what is deleted and that Kyro
    // Code loses it too (the engine's own question, read first, is answered by it)
    const pdf = yours.locator("[data-bundle=pdf]");
    await pdf.getByRole("button", { name: "More for pdf" }).click();
    await page.getByRole("menuitem", { name: /Remove/ }).click();
    const rm = pdf.getByRole("group", { name: "Remove pdf?" });
    await expect(rm).toContainText("Remove pdf from both apps?");
    await expect(pdf.getByRole("note")).toContainText("C:\\Users\\you\\.kyro\\plugins\\pdf is deleted.");
    await expect(pdf.getByRole("note")).toContainText("Kyro Code loses it too");
    await shot(page, dir, `mock-skills-${theme}-remove`);
    await rm.getByRole("button", { name: "Remove it" }).click();
    await expect(yours.locator("[data-bundle=pdf]")).toHaveCount(0);
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(yours.getByRole("status")).toContainText("Removed pdf");

    // a plugin added in Extensions: removed as Extensions does (kyro skill would refuse it), its folder named
    const git = yours.locator("[data-bundle=git-tools]");
    await expect(git.getByRole("button", { name: "Update" })).toHaveCount(0);
    await git.getByRole("button", { name: "More for git-tools" }).click();
    await page.getByRole("menuitem", { name: /Remove/ }).click();
    await expect(git.getByRole("note")).toContainText("a plugin added in Extensions");
    await git.getByRole("group", { name: "Remove git-tools?" }).getByRole("button", { name: "Remove it" }).click();
    await expect(yours.locator("[data-bundle=git-tools]")).toHaveCount(0);
    await expect(yours.getByRole("alert")).toHaveCount(0);

    // another app's skills: its own pick list (each with its line) is the one question; no "Install it?" after
    await found.getByRole("button", { name: "Import from Claude Code…" }).click();
    const imp = page.getByRole("dialog", { name: "Import from Claude Code" });
    await expect(imp).toContainText("Test a local web app with Playwright");
    await expect(imp.getByRole("group", { name: "Skills to import" })).toBeVisible();
    await imp.getByText("mcp-builder", { exact: true }).click();
    await imp.getByText("canvas-design", { exact: true }).click();
    await imp.getByRole("button", { name: "Import 2" }).click();
    await expect(imp).toBeHidden();
    await expect(found.getByRole("status")).toContainText("Installed claude-canvas-design");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(sw(yours, "claude-mcp-builder")).toBeVisible();

    // "Use in place": another app's folder read as it is, after its one question
    await found.getByRole("button", { name: "Use pi's skills in place" }).click();
    const use = page.getByRole("dialog", { name: "Use these skills folders?" });
    await use.getByRole("button", { name: "Use them" }).click();
    const folders = sec.locator(".group").filter({ has: page.getByRole("heading", { name: "Other apps' skill folders" }) });
    await expect(folders).toContainText("C:\\Users\\you\\.pi\\agent\\skills");
    await shot(page, dir, `mock-skills-${theme}-after`);

    // the phone-narrow window: no sideways scroll, the switches on their rows
    await page.setViewportSize({ width: 390, height: 844 });
    await sec.scrollIntoViewIfNeeded();
    await noSideScroll(page, sec);

    const t = (await sw(yours, "docx").boundingBox())!;
    expect(t.x + t.width).toBeLessThanOrEqual(390);
    await sec.getByRole("heading", { level: 2 }).scrollIntoViewIfNeeded();
    await shot(page, dir, `mock-skills-${theme}-390`);
    await yours.scrollIntoViewIfNeeded();
    await shot(page, dir, `mock-skills-${theme}-390-list`);
    expect(errors).toEqual([]);
  });
}

test("Settings › Skills: empty, loading and error, and the link rows from Extensions", async ({ page, mockURL }, testInfo) => {
  const dir = shotsDir(testInfo.outputPath("skills"));
  const errors = await start(page, mockURL, "dark");
  for (const [look, want] of [
    ["empty", /No skills yet\. Add one from a link above/],
    ["slow", null],
    ["error", /Kyro could not list the skills: the engine could not answer/],
  ] as const) {
    await send(page, "skills state " + look);
    await expect(page.getByText(`Settings › Skills now reads: ${look}.`)).toBeVisible();
    const sec = await openSection(page, "skills");
    const yours = sec.locator(".group").filter({ has: page.getByRole("heading", { name: "Your skills" }) });
    if (want) await expect(yours).toContainText(want);
    else await expect(yours.locator(".skeleton[aria-busy=true]").first()).toBeVisible();
    if (look === "error") {
      await expect(yours.getByRole("button", { name: "Try again" })).toBeVisible();
      // the error once, in the card that can try again; the others wait for it
      await expect(sec.getByRole("alert")).toHaveCount(1);
      await expect(sec.locator(".group").filter({ has: page.getByRole("heading", { name: "Other apps' skill folders" }) })).toContainText("The folders show once Kyro can read the skills.");
    }
    await shot(page, dir, `mock-skills-${look}`);
    await close(page);
  }
  await send(page, "skills state full");

  // Extensions' Skills card is one row that shows this section
  const ext = await openSection(page, "extensions");
  const row = ext.getByRole("link", { name: /Skills have their own section/ });
  await row.click();
  await expect(page.locator("section#set-skills").getByRole("heading", { level: 2 })).toBeInViewport();
  const nav = page.getByRole("navigation", { name: "Settings sections" });
  await expect(nav.locator('a[href="#set-skills"]')).toHaveAttribute("aria-current", "location");
  // and Search settings finds its rows
  await nav.getByRole("searchbox").fill("automatic saving");
  await expect(nav.getByRole("button", { name: /Automatic saving/ })).toBeVisible();
  await nav.getByRole("searchbox").fill("add from a link");
  await expect(nav.getByRole("button", { name: /Add from a link.*Skills/ })).toBeVisible();
  await close(page);
  expect(errors).toEqual([]);
});

test("Settings › Skills: a change made while the session works is loaded once its turn is over", async ({ page, mockURL }) => {
  const errors = await start(page, mockURL, "dark");
  await send(page, "add light and dark themes to the settings page");
  await expect(page.locator("[data-testid=composer]").getByRole("button", { name: "Stop" }).first()).toBeVisible();
  const sec = await openSection(page, "skills");
  const yours = sec.locator(".group").filter({ has: page.getByRole("heading", { name: "Your skills" }) });
  await sw(yours, "docx").click();
  await expect(sw(yours, "docx")).toHaveAttribute("aria-checked", "false");
  await expect(yours.getByRole("status")).toContainText("This session loads it once Kyro finishes this turn.");
  // nothing more to do: the turn ends, the session reloads it, and the line says so
  await expect(yours.getByRole("status")).toContainText("Loaded in this session too.", { timeout: 60_000 });
  await expect(yours.getByRole("status")).not.toContainText("once Kyro finishes this turn");
  expect(errors).toEqual([]);
});
