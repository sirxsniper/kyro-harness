// The kd-014 review's window findings against the mock (the frontend in
// the installed Edge, headless): a long conversation's "Your messages" in
// the Sessions view scrolls to its last message; after a chat is picked in
// the rail, the chat's keys (Page Up) work at once; one Esc never throws
// away a form typed in Settings.

import { test, expect } from "../lib/fixtures.ts";
import { openSection, send, start } from "./settings-mock-lib.ts";
import type { Page } from "@playwright/test";

async function idle(page: Page): Promise<void> {
  await expect(page.locator('[id^="kdc-hint-"]')).toContainText("Enter sends", { timeout: 30_000 });
}

async function chat(page: Page, n: number): Promise<void> {
  for (let i = 1; i <= n; i++) {
    await send(page, `message number ${i}`);
    await expect(page.locator('[data-kind="user_message"]')).toHaveCount(i, { timeout: 30_000 });
    await idle(page);
  }
}

test("the Sessions view's Your messages scrolls to a long conversation's last message", async ({ page, mockURL }) => {
  const errors = await start(page, mockURL, "dark");
  // short enough that the mock's three messages (one with a picture and a song) do not fit
  await page.setViewportSize({ width: 1440, height: 440 });
  await page.keyboard.press("Control+h");
  const view = page.getByRole("region", { name: "Sessions" });
  await expect(view).toBeVisible();
  await view.getByRole("option", { name: /Fix the login redirect/ }).click();
  const detail = view.getByRole("main", { name: "The session" });
  const timeline = detail.getByRole("list", { name: "Your messages" });
  await expect(timeline.locator("li")).toHaveCount(3);
  // the list is whole and the column scrolls (before: the list was cut at the column's foot, and nothing scrolled)
  const m = await detail.evaluate((el) => {
    const ol = el.querySelector("ol.timeline") as HTMLElement;
    return { client: el.clientHeight, scroll: el.scrollHeight, ol: ol.clientHeight, olScroll: ol.scrollHeight };
  });
  expect(m.ol, JSON.stringify(m)).toBe(m.olScroll);
  expect(m.scroll, JSON.stringify(m)).toBeGreaterThan(m.client);
  await detail.hover();
  await page.mouse.wheel(0, 4000);
  const last = timeline.locator("li").last();
  await expect(last.getByRole("button", { name: "Rewind to before" })).toBeInViewport();
  expect(errors).toEqual([]);
});

test("after a chat is picked in the rail, Page Up moves the chat at once", async ({ page, mockURL }) => {
  const errors = await start(page, mockURL, "dark");
  await page.setViewportSize({ width: 1440, height: 640 });
  await chat(page, 3);
  const mine = (await page.locator('button.session[aria-current="page"] .stitle').innerText()).trim();
  // a second session, then the first one picked in the rail by a click
  await page.keyboard.press("Control+n");
  await expect(page.locator('[data-kind="user_message"]')).toHaveCount(0);
  await page.locator("button.session", { has: page.locator(".stitle", { hasText: mine }) }).first().click();
  await expect(page.locator('[data-kind="user_message"]')).toHaveCount(3);
  const log = page.getByRole("log", { name: "Conversation" });
  await page.waitForTimeout(400);
  const before = await log.evaluate((el) => el.scrollTop);
  expect(before).toBeGreaterThan(0);
  await page.keyboard.press("PageUp");
  await expect.poll(() => log.evaluate((el) => el.scrollTop)).toBeLessThan(before);
  // the keys went to the message box, where the next words go too
  const inBox = () => page.evaluate(() => (document.activeElement as HTMLElement | null)?.dataset.messageBox !== undefined);
  expect(await inBox()).toBe(true);
  // the chat on screen picked again (the review's case: focus stayed on the row, and Page Up moved 0 px)
  await page.keyboard.press("Control+End");
  await expect.poll(() => log.evaluate((el) => el.scrollTop)).toBeGreaterThanOrEqual(before - 2);
  await page.locator('button.session[aria-current="page"]').click();
  const end = await log.evaluate((el) => el.scrollTop);
  await page.keyboard.press("PageUp");
  await expect.poll(() => log.evaluate((el) => el.scrollTop)).toBeLessThan(end);
  expect(await inBox()).toBe(true);
  expect(errors).toEqual([]);
});

test("one Esc keeps a form typed in Settings, the next closes Settings; with nothing typed one Esc closes it", async ({ page, mockURL }) => {
  const errors = await start(page, mockURL, "dark");
  const settings = page.locator("[data-testid=settings]");
  const sec = await openSection(page, "extensions");
  await sec.getByRole("button", { name: "Add an MCP server" }).click();
  const form = sec.getByRole("form", { name: "Add an MCP server" });
  const name = form.getByRole("textbox", { name: "Name", exact: true });
  await name.fill("sentry");
  await name.press("Escape");
  // Settings and the form stay, with the name, and the window says what the next Esc does
  await expect(settings).toBeVisible();
  await expect(name).toHaveValue("sentry");
  await expect(page.getByText("What you typed is kept")).toBeVisible();
  await page.waitForTimeout(300);
  await expect(settings).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(settings).toBeHidden();
  // nothing typed: one Esc closes Settings, as before
  await openSection(page, "extensions");
  await page.keyboard.press("Escape");
  await expect(settings).toBeHidden();
  expect(errors).toEqual([]);
});
