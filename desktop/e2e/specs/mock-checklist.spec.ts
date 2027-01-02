// The locked checklist in Kyro Desktop against the mock (the frontend in
// the installed Edge, headless; the mock's data is the core's desktop part:
// frontend/src/areas/panel/dev/checklist.ts): the plan box with the list
// that approving locks (Asked and Needed, each item's proof and command,
// Nice, Left out, the notes, the lock line under the question); the Work
// tab's Checklist section at work (Kyro's count and line, what needs work
// first, the proven ones folded, the nice ones in one line, what was left
// out and assumed, Drop list with its confirm, which runs /checklist off);
// the block Kyro ends a reply with, line by line, warn while items are
// open and ok when done; Settings' row; wide (1440) and narrow (900, the
// panel as a drawer) windows with nothing scrolling sideways, light and
// dark. Whole-window screenshots go to $KD_SHOTS.

import type { Locator, Page } from "@playwright/test";
import { test, expect } from "../lib/fixtures.ts";
import { closeSettings, group, openSection, send, shot as take, shotsDir, start } from "./settings-mock-lib.ts";

/** A whole-window picture once the window is still (a drawer or a section that just opened has finished moving). */
async function shot(page: Page, dir: string, name: string): Promise<void> {
  await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {}))));
  await take(page, dir, name);
}

/** The right panel's Work tab, opened (a drawer below 1280 px). */
async function workTab(page: Page): Promise<Locator> {
  const w = page.viewportSize()?.width ?? 1440;
  const tabs = page.getByRole("tablist", { name: "Right panel" });
  if (w < 1280 && !(await tabs.isVisible().catch(() => false))) await page.getByRole("button", { name: /right panel/ }).click();
  await expect(tabs).toBeVisible();
  await tabs.getByRole("tab", { name: /Work/ }).click();
  const sec = page.locator("section.cl");
  await expect(sec).toBeVisible();
  return sec;
}

/** Nothing in the window scrolls sideways, and nothing in el runs past its right edge. */
async function fits(page: Page, el: Locator): Promise<void> {
  const r = await el.evaluate((s: HTMLElement) => {
    const edge = s.getBoundingClientRect().right;
    const past: string[] = [];
    for (const e of s.querySelectorAll<HTMLElement>("*")) {
      const b = e.getBoundingClientRect();
      if (b.width > 0 && b.right > edge + 1 && past.length < 5) past.push(`${e.tagName.toLowerCase()}.${[...e.classList].join(".")} ${Math.round(b.right - edge)} px`);
    }
    return { page: document.documentElement.scrollWidth - document.documentElement.clientWidth, past };
  });
  expect(r.page, "the page scrolls sideways").toBeLessThanOrEqual(0);
  expect(r.past, "runs past the edge").toEqual([]);
}

for (const theme of ["dark", "light"] as const) {
  test(`the plan box shows the checklist that approving locks (${theme})`, async ({ page, mockURL }, testInfo) => {
    const dir = shotsDir(testInfo.outputPath("checklist"));
    const errors = await start(page, mockURL, theme);
    await send(page, "checklist plan");
    const doc = page.locator('[data-kdp="document"]');
    await expect(doc).toBeVisible();
    const box = doc.locator('[data-kdp="checklist-box"]');
    await expect(box).toBeVisible();
    await expect(doc.locator("dt", { hasText: "Checklist" })).toContainText("locks when you approve");
    await expect(box).toContainText("15 must · 3 nice · 1 left out");
    await expect(box.locator(".cap").first()).toContainText("Asked 5");
    await expect(box.locator("li").filter({ hasText: "BOOK.make" })).toContainText("npm test -- booking");
    await expect(box.locator("li").filter({ hasText: "O.bootme" })).toContainText("for you to check");
    await expect(box).toContainText("UI.themes, UI.meta, U.ci");
    await expect(box).toContainText("AUTH.mail (no email");
    await expect(box).toContainText("Checked for what is missing by a fresh reviewer.");
    // the other sections stay as they were, and the question says the lock
    await expect(doc.locator("dt", { hasText: "Risks" })).toBeVisible();
    await expect(page.getByText("Approving also locks its checklist: 15 must items")).toBeVisible();
    await doc.getByRole("button", { name: "Show all" }).click();
    await fits(page, doc);
    await doc.locator("dt", { hasText: "Checklist" }).evaluate((e) => e.scrollIntoView({ block: "start" }));
    await shot(page, dir, `checklist-plan-${theme}-1440`);
    await page.setViewportSize({ width: 900, height: 900 });
    await expect(box).toBeVisible();
    await fits(page, doc);
    await doc.locator("dt", { hasText: "Checklist" }).evaluate((e) => e.scrollIntoView({ block: "start" }));
    await shot(page, dir, `checklist-plan-${theme}-900`);
    expect(errors).toEqual([]);
  });

  test(`the Work tab's Checklist at work, its block, and Drop list (${theme})`, async ({ page, mockURL }, testInfo) => {
    const dir = shotsDir(testInfo.outputPath("checklist"));
    const errors = await start(page, mockURL, theme);
    await send(page, "checklist");
    // the status bar's chip: Kyro's count wherever the panel is
    await expect(page.locator(".kd-chip", { hasText: "checklist 6/14 · 1 blocked" })).toBeVisible();
    const sec = await workTab(page);
    await expect(sec.getByRole("heading", { name: "Checklist" })).toBeVisible();
    await expect(sec.locator(".kdp-chip")).toHaveText("blocked");
    await expect(sec).toContainText("6 of 14 must proven");
    await expect(sec).toContainText("6/14 must · 1 blocked · 1 for you · next ADM.book · locked by you");
    await expect(sec.getByRole("progressbar", { name: "Must items proven" })).toHaveAttribute("aria-valuenow", "6");
    // what needs work first: blocked, failed, changed since its proof, then open
    const todo = sec.getByRole("list", { name: "Still to prove" }).locator("li");
    await expect(todo.nth(0)).toContainText("DATA.backup");
    await expect(todo.nth(0)).toContainText("blocked: needs the shop's NAS");
    await expect(todo.nth(1)).toContainText("AUTH.authz");
    await expect(todo.nth(1)).toContainText("its check failed");
    await expect(todo.nth(2)).toContainText("changed since its proof");
    await expect(todo).toHaveCount(8);
    await expect(sec.getByRole("button", { name: "Show all 9 still to prove" })).toBeVisible();
    await expect(sec).toContainText("UI.themes, UI.meta, U.ci");
    // the block that ended the reply, line by line
    const block = page.locator('[data-kdp="notice"]', { hasText: "Checklist (Kyro):" });
    await expect(block).toHaveClass(/warn/);
    await expect(block.locator(".more").first()).toContainText("Not proven: ADM.book, AUTH.session");
    await fits(page, sec);
    await shot(page, dir, `checklist-work-${theme}-1440`);

    // everything unfolded: all still to prove, the proven ones with their proof, the notes
    await sec.getByRole("button", { name: "Show all 9 still to prove" }).click();
    await expect(todo).toHaveCount(9);
    await sec.getByRole("button", { name: "6 proven" }).click();
    await expect(sec.getByRole("list", { name: "Proven" }).locator("li")).toHaveCount(6);
    await expect(sec.getByRole("list", { name: "Proven" })).toContainText("proven: pictures #4 #5");
    await sec.getByRole("button", { name: "1 left out, notes" }).click();
    await expect(sec.locator(".facts")).toContainText("AUTH.mail");
    await expect(sec.locator(".facts")).toContainText("Assumed: one shop, one owner account");
    await expect(sec.locator(".facts")).toContainText("for what is missing by a fresh reviewer");
    await fits(page, sec);
    await sec.getByRole("list", { name: "Proven" }).evaluate((e) => e.scrollIntoView({ block: "center" }));
    await shot(page, dir, `checklist-work-${theme}-1440-proven`);
    await sec.locator(".facts").evaluate((e) => e.scrollIntoView({ block: "end" }));
    await shot(page, dir, `checklist-work-${theme}-1440-notes`);

    // narrow: the panel is a drawer, the section fits it
    await page.setViewportSize({ width: 900, height: 900 });
    const narrow = await workTab(page);
    await narrow.getByRole("heading", { name: "Checklist" }).scrollIntoViewIfNeeded();
    await fits(page, narrow);
    await shot(page, dir, `checklist-work-${theme}-900`);

    // Drop list asks first; Drop it runs /checklist off and the section goes
    await narrow.getByRole("button", { name: "Drop list" }).scrollIntoViewIfNeeded();
    await narrow.getByRole("button", { name: "Drop list" }).click();
    await expect(narrow.getByRole("group", { name: "Drop this checklist?" })).toBeVisible();
    await shot(page, dir, `checklist-drop-${theme}-900`);
    await narrow.getByRole("button", { name: "Keep it" }).click();
    await expect(narrow.getByRole("button", { name: "Drop list" })).toBeVisible();
    await narrow.getByRole("button", { name: "Drop list" }).click();
    await narrow.getByRole("button", { name: "Drop it" }).click();
    await expect(page.locator("section.cl")).toHaveCount(0);
    await expect(page.locator(".kd-chip", { hasText: "checklist" })).toHaveCount(0);
    await expect(page.getByText("Checklist dropped")).toBeVisible();
    expect(errors).toEqual([]);
  });

  test(`a finished checklist: done, audited, the block ok, and Settings' row (${theme})`, async ({ page, mockURL }, testInfo) => {
    const dir = shotsDir(testInfo.outputPath("checklist"));
    const errors = await start(page, mockURL, theme);
    await send(page, "checklist done");
    const sec = await workTab(page);
    await expect(sec.locator(".kdp-chip")).toHaveText("done · audited");
    await expect(sec).toContainText("14 of 14 must proven");
    await expect(sec.getByRole("list", { name: "Still to prove" }).locator("li")).toHaveCount(1); // O.bootme, for you
    await expect(sec).toContainText("for you to check");
    await expect(sec.locator(".audit")).toHaveText("A fresh audit agreed with every item.");
    await expect(sec.getByRole("button", { name: "14 proven" })).toBeVisible();
    await expect(page.locator('[data-kdp="notice"]', { hasText: "Checklist (Kyro):" })).toHaveClass(/ok/);
    await expect(page.locator(".kd-chip", { hasText: "checklist done" })).toBeVisible();
    await fits(page, sec);
    await shot(page, dir, `checklist-done-${theme}-1440`);

    // Settings › Behaviour: the engine's row, on
    const beh = await openSection(page, "behaviour");
    const row = group(beh, page, "Edits, plans and goals");
    await expect(row.getByRole("switch", { name: "Locked checklist for big tasks" })).toHaveAttribute("aria-checked", "true");
    await row.getByText("Locked checklist for big tasks").first().scrollIntoViewIfNeeded();
    await shot(page, dir, `checklist-settings-${theme}-1440`);
    await closeSettings(page);
    expect(errors).toEqual([]);
  });
}
