// Streaming in the real window (design spec 6f, 6g, 8; board Streaming):
// the activity strip with its words, timer and buttons, the status bar's
// tok/s, frames at most 30 a second and a reply drawn by appending (the
// same nodes grow), Stop with Esc ending the server's request, talking
// while Kyro works (at its next step, after this turn, take back, the
// split Send menu), live thinking opened from the strip, a silent server,
// and nothing moving once idle.

import { test, expect } from "../lib/fixtures.ts";
import { box, countIn, files, idle, running, script, shot, state, status } from "./session-lib.ts";

const dark = { theme: "dark", motion: "full", thinking: "collapsed" };

test("a streamed reply: the strip, tok/s, at most 30 frames a second, drawn by appending; Esc stops it and the request", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("slow reply please");
  const strip = box(page).getByRole("status").filter({ hasText: /Writing|Thinking|Working/ });
  await expect(strip).toBeVisible();
  await expect(strip.getByRole("button", { name: /Stop/ })).toBeVisible();
  await expect(strip).toContainText(/turn \d+s/);
  await expect(page.getByRole("contentinfo", { name: "Status" })).toContainText(/writing\s*[\d.]+\s*tok\/s/, { timeout: 15_000 });
  // the strip says what it does, with the speed (design 6f: "Writing" with "42.1 tok/s")
  await expect(strip).toContainText(/Writing\s*[\d.]+\s*tok\/s/);
  await shot(app, "streaming-activity-strip");

  // The reply grows in the same element: appended, never drawn again.
  const md = page.getByRole("log", { name: "Conversation" }).locator(".md").last();
  await expect(md).toContainText("Slowly");
  const first = await md.elementHandle();
  const firstNode = await md.evaluate((el) => {
    (el as any).__kdsMark = 1;
    return el.firstElementChild?.outerHTML.length ?? 0;
  });
  const len0 = (await md.innerText()).length;
  // frames while it streams: at most 30 a second (the core's pace)
  await app.clearEvents();
  await page.waitForTimeout(2000);
  const frames = (await app.events("kd:frame")).filter((e) => e.data?.session === id).length;
  expect(frames).toBeGreaterThan(5);
  expect(frames).toBeLessThanOrEqual(64);
  const len1 = (await md.innerText()).length;
  expect(len1).toBeGreaterThan(len0);
  expect(await first!.evaluate((el) => el.isConnected && (el as any).__kdsMark === 1)).toBe(true);
  expect(firstNode).toBeGreaterThan(0);

  // Esc stops the turn; the server's request ends with it.
  await page.keyboard.press("Escape");
  await idle(app, id);
  await expect(page.getByRole("log", { name: "Conversation" })).toContainText(/Stopped|stopped/);
  // only the "Stopped." notice stays: no "Stopping…" line, no footer for a
  // turn that changed nothing (design spec 6f, 7)
  expect(await countIn(app, "Stopping")).toBe(0);
  expect(await countIn(app, "Stopped")).toBe(1);
  const req = (await app.fake!.chats()).find((r) => r.turn === "slow");
  expect(req?.outcome).not.toBe("done");
  await shot(app, "streaming-stopped");

  // Idle: the strip goes, nothing moves, and the status bar says ready.
  await expect(strip).toBeHidden();
  await page.waitForTimeout(1500);
  expect(await running(page)).toBe(0);
  await expect(page.getByRole("contentinfo", { name: "Status" })).toContainText(/ready/);
});

test("talking while Kyro works: at its next step, take back, after this turn, the split Send menu", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("slow reply please");
  await expect(box(page).getByRole("button", { name: "Stop" }).first()).toBeVisible();

  // Enter while it works: read at its next step; the queue strip shows it; the hint says so.
  await expect(box(page)).toContainText("Enter: at its next step");
  await app.composer().fill("also check the readme");
  await app.composer().press("Enter");
  const queue = page.getByLabel("Messages Kyro has not read yet");
  await expect(queue).toContainText(/At its next step|Queued/);
  await expect(queue).toContainText("also check the readme");
  await expect.poll(async () => ((await state(app, id)).queue ?? []).length).toBe(1);
  // Kyro has not read it yet: it is in the queue strip only, not also in the conversation.
  expect(await countIn(app, "also check the readme")).toBe(0);
  await shot(app, "streaming-queue-next-step");

  // Take back: the text comes back into the box; the queue is empty, and the
  // conversation never shows it, only the line saying where it went.
  const conversation = page.getByRole("log", { name: "Conversation" });
  await queue.getByRole("button", { name: "Take back" }).click();
  await expect.poll(async () => ((await state(app, id)).queue ?? []).length).toBe(0);
  await expect(app.composer()).toHaveValue("also check the readme");
  expect(await countIn(app, "also check the readme")).toBe(0);
  await expect(conversation).toContainText("Your messages Kyro had not read are back in the message box.");

  // The split Send: its menu has the three ways; After this turn queues it for later.
  await box(page).getByRole("button", { name: "More ways to send" }).click();
  const menu = page.getByRole("menu").filter({ hasText: "After this turn" });
  await expect(menu.getByRole("menuitem", { name: /At its next step/ })).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: /As a side question/ })).toBeVisible();
  await shot(app, "streaming-split-send-menu");
  await menu.getByRole("menuitem", { name: /After this turn/ }).click();
  await expect(queue).toContainText("After this turn");
  await expect.poll(async () => ((await state(app, id)).queue ?? [])[0]?.when).toBe("after_turn");

  // Tab: another one after this turn; Alt ↑ takes what Kyro has not read back
  // into the box (the engine takes back the unread messages together).
  await app.composer().fill("and one more");
  await app.composer().press("Tab");
  await expect.poll(async () => ((await state(app, id)).queue ?? []).length).toBe(2);
  await app.composer().press("Alt+ArrowUp");
  await expect(app.composer()).toHaveValue(/and one more/);
  await expect.poll(async () => ((await state(app, id)).queue ?? []).length).toBe(0);
  await expect(queue).toBeHidden();
  await expect(conversation).not.toContainText("and one more");

  // Send it after this turn again; when the turn ends, it is sent: the model gets it.
  await app.composer().fill("also check the readme");
  await app.composer().press("Tab");
  await expect.poll(async () => ((await state(app, id)).queue ?? [])[0]?.when).toBe("after_turn");
  await expect.poll(async () => (await app.fake!.chats()).some((r) => r.user === "also check the readme"), { timeout: 60_000 }).toBe(true);
  await idle(app, id, 60_000);
  await expect(conversation).toContainText("Fake reply to: also check the readme");
  // once as the turn's own message, once in the reply: never a second bubble
  expect(await countIn(app, "also check the readme")).toBe(2);
});

test("live thinking: Show thinking in the strip opens it with its newest lines and caret; after, the fold says how long", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("ponder this");
  const strip = box(page).getByRole("status").filter({ hasText: /Thinking|Working/ });
  await expect(strip).toBeVisible();
  await expect.poll(async () => (await app.transcript(id)).items.some((i) => i.kind === "reasoning"), { timeout: 15_000 }).toBe(true);
  await strip.getByRole("button", { name: /Show thinking/ }).click();
  const open = page.locator(".open").filter({ hasText: "Thinking" }).last();
  await expect(open).toBeVisible();
  await expect(open.locator(".kd-caret")).toBeVisible();
  await expect(open).toContainText(/\d+ earlier lines? above/, { timeout: 15_000 });
  await shot(app, "streaming-live-thinking");
  await idle(app, id, 60_000);
  await page.keyboard.press("Control+t");
  // a thought of 10 s or more keeps its fold: "Thought for 10.2s"
  await expect(page.getByRole("button", { name: /Thought for \d+(\.\d)?s/ }).last()).toBeVisible();
  await expect(open.locator(".kd-caret")).toHaveCount(0);
});

test("a silent server: Kyro stays working without a reply; Stop in the strip ends it and the request", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("hang on");
  await app.waitForText("Starting…");
  await page.waitForTimeout(2500);
  expect(await status(app, id)).toBe("working");
  const strip = box(page).getByRole("status").filter({ hasText: /Writing|Working|Waiting|Thinking/ });
  await expect(strip).toBeVisible();
  await shot(app, "streaming-silent-server");
  await strip.getByRole("button", { name: /Stop/ }).click();
  await idle(app, id);
  await expect.poll(async () => (await app.fake!.chats()).find((r) => r.turn === "hang")?.outcome).toMatch(/gone|dropped|hung/);
  // the words it had written stay
  await expect(page.getByRole("log", { name: "Conversation" })).toContainText("Starting…");
});
