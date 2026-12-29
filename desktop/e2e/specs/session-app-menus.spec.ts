// The session's menus and keys in the real window (kd-014 sweep): Rewind to
// here and Fork from here start on that message, a rename is sent once, F2
// from the message box renames, a right-click on a rail row opens its
// menu, Ctrl K finds the window's own settings, the status bar's model
// closes everything once a model is picked, and a toast keeps off the
// newest reply.

import { test, expect, type App, type LaunchOptions } from "../lib/fixtures.ts";
import { countIn, files, idle, script, shot } from "./session-lib.ts";

const dark = { theme: "dark", motion: "full", thinking: "collapsed" };

async function twoMessages(launch: (o: LaunchOptions) => Promise<App>) {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const log = page.getByRole("log", { name: "Conversation" });
  await app.sendMessage("first message for the menus");
  await app.waitForText("Fake reply to: first message for the menus");
  await idle(app, id);
  await app.sendMessage("second message for the menus");
  await app.waitForText("Fake reply to: second message for the menus");
  await idle(app, id);
  return { app, page, id, log };
}

test("Rewind to here and Fork from here start on that message", async ({ launch }) => {
  const { app, page, id, log } = await twoMessages(launch);

  // Rewind to here on the first message: its dialog goes straight to what
  // goes back, for that message (no list of every message to pick from).
  const first = log.locator('[data-kind="user_message"]').filter({ hasText: "first message for the menus" });
  await first.hover();
  await first.getByRole("button", { name: "Rewind to here" }).click();
  const rd = page.locator("dialog.rd[open]");
  await expect(rd.locator("#kdp-rd-t")).toHaveText(/Rewind to before: “first message for the menus”/, { timeout: 20_000 });
  await shot(app, "menus-rewind-to-here");
  await rd.getByRole("button", { name: "Close" }).click();
  await expect(rd).toHaveCount(0);
  await idle(app, id);

  // Fork from here on the second message: that message is the one chosen.
  const second = log.locator('[data-kind="user_message"]').filter({ hasText: "second message for the menus" });
  await second.hover();
  await second.getByRole("button", { name: "Fork from here" }).click();
  await expect(rd.locator("#kdp-rd-t")).toHaveText(/Fork a new session from where/);
  await expect(rd.locator("label.opt.on")).toContainText("second message for the menus");
  await shot(app, "menus-fork-from-here");
  await rd.getByRole("button", { name: "Close" }).click();
  await expect(rd).toHaveCount(0);
  await idle(app, id);
  expect((await app.sessions()).length).toBe(1);
});

test("Rewind to here and Fork from here on an older message with the same words start on that one", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const log = page.getByRole("log", { name: "Conversation" });
  for (const [text, n] of [["same words", 1], ["same words", 2], ["same words again", 1]] as const) {
    await app.sendMessage(text);
    await expect(log.getByText(`Fake reply to: ${text}`, { exact: true })).toHaveCount(n, { timeout: 30_000 });
    await idle(app, id);
  }
  // the oldest "same words": the rewind goes back all 3 turns, not 2 (the newer one's)
  const oldest = log.locator('[data-kind="user_message"]').filter({ has: page.locator(".bubble", { hasText: /^\s*same words\s*$/ }) }).first();
  await oldest.hover();
  await oldest.getByRole("button", { name: "Rewind to here" }).click();
  const rd = page.locator("dialog.rd[open]");
  await expect(rd.locator("#kdp-rd-t")).toHaveText(/Rewind to before: “same words”/, { timeout: 20_000 });
  await expect(rd.locator("p.sent")).toContainText("goes back 3 turns");
  await rd.getByRole("button", { name: "Close" }).click();
  await expect(rd).toHaveCount(0);
  await idle(app, id);
  // Fork from it: the last option (newest first: All of it, again, same, same) is the one chosen
  await oldest.hover();
  await oldest.getByRole("button", { name: "Fork from here" }).click();
  await expect(rd.locator("#kdp-rd-t")).toHaveText(/Fork a new session from where/);
  await expect(rd.locator("label.opt")).toHaveCount(4);
  await expect(rd.locator("label.opt").nth(3)).toHaveClass(/(^|\s)on(\s|$)/);
  await shot(app, "menus-fork-older-same-words");
  await rd.getByRole("button", { name: "Close" }).click();
  await expect(rd).toHaveCount(0);
  expect((await app.sessions()).length).toBe(1);
});

test("a rename from the header is sent once (Enter, then the field's blur)", async ({ launch }) => {
  const { app, page } = await twoMessages(launch);
  await page.locator(".header h1").dblclick();
  const field = page.getByRole("textbox", { name: "Session name" });
  await expect(field).toBeVisible();
  await field.fill("Renamed once");
  await field.press("Enter");
  await expect(page.locator(".header h1")).toHaveText("Renamed once");
  await page.waitForTimeout(1500);
  expect(await countIn(app, "This session is called")).toBe(1);
  // Esc leaves the name as it was (its blur renamed it before)
  await page.locator(".header h1").dblclick();
  await field.fill("Not this one");
  await field.press("Escape");
  await page.waitForTimeout(1500);
  await expect(page.locator(".header h1")).toHaveText("Renamed once");
  expect(await countIn(app, "This session is called")).toBe(1);
});

test("F2 with the keys in the message box (as after a send) renames the session", async ({ launch }) => {
  const { app, page } = await twoMessages(launch);
  await app.composer().click();
  await page.keyboard.press("F2");
  const field = page.getByRole("textbox", { name: "Session name" });
  await expect(field).toBeVisible();
  await field.fill("Named with F2");
  await field.press("Enter");
  await expect(page.locator(".header h1")).toHaveText("Named with F2");
});

test("a right-click on a rail row opens its menu at the row", async ({ launch }) => {
  const { app, page } = await twoMessages(launch);
  const row = page.locator(".srow button.session").filter({ hasText: "first message for the menus" });
  await row.click({ button: "right" });
  const menu = page.getByRole("menu", { name: "first message for the menus" });
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: /Close the session/ })).toBeVisible();
  const r = (await row.boundingBox())!;
  const m = (await menu.boundingBox())!;
  expect(Math.abs(m.y - (r.y + r.height))).toBeLessThan(24);
  await shot(app, "menus-rail-right-click");
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
});

test("Ctrl K finds the window's own settings: theme opens Appearance", async ({ launch }) => {
  const { app, page } = await twoMessages(launch);
  await app.composer().click();
  await page.keyboard.press("Control+k");
  const pal = page.getByRole("dialog", { name: "Command palette" });
  await expect(pal).toBeVisible();
  await pal.getByRole("combobox").fill("theme");
  const row = pal.getByRole("option").filter({ hasText: /^Theme/ });
  await expect(row).toBeVisible();
  await expect(pal).not.toContainText("No command named");
  await shot(app, "menus-palette-theme");
  await row.click();
  await expect(page.locator("[data-testid=settings]")).toBeVisible();
  await expect(page.locator("section#set-appearance")).toBeInViewport();
  await page.keyboard.press("Escape");
  await expect(page.locator("[data-testid=settings]")).toBeHidden();
});

test("the status bar's model: Options and the flyout close once a model is picked, or with one Esc", async ({ launch }) => {
  const { app, page, id } = await twoMessages(launch);
  const status = page.getByRole("contentinfo", { name: "Status" });
  await status.getByRole("button", { name: /fake-model/ }).click();
  const opts = page.getByRole("dialog", { name: "Options for this session" });
  const fly = page.getByRole("dialog", { name: "Choose a model" });
  await expect(fly).toBeVisible();
  await fly.getByRole("button", { name: /other-model/ }).first().click();
  await expect(fly).toBeHidden();
  await expect(opts).toBeHidden();
  await expect.poll(async () => (await app.transcript(id)).state.status?.model_name ?? (await app.transcript(id)).state.status?.model).toMatch(/other-model/);
  // again, closed with one Esc this time
  await status.getByRole("button", { name: /other-model/ }).click();
  await expect(fly).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(fly).toBeHidden();
  await expect(opts).toBeHidden();
  await shot(app, "menus-model-picked");
});

test("a toast (a reply copied) keeps to the right panel's column, off the newest reply", async ({ launch }) => {
  const { app, page, log } = await twoMessages(launch);
  await log.locator(".reply").last().hover();
  await log.getByRole("button", { name: "Copy", exact: true }).last().click();
  const toast = page.getByRole("region", { name: "Notices" }).getByRole("status").first();
  await expect(toast).toBeVisible();
  const t = (await toast.boundingBox())!;
  const reply = (await log.locator(".reply").last().boundingBox())!;
  const panel = (await page.locator(".rightcol").boundingBox())!;
  expect(t.x).toBeGreaterThanOrEqual(panel.x);
  expect(t.x > reply.x + reply.width || t.y > reply.y + reply.height || t.y + t.height < reply.y).toBe(true);
  await shot(app, "menus-toast-beside-the-reply");
});
