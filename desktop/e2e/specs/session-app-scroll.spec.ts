// A long conversation in the real window (the owner's report of 12-29:
// "Chat does not have a scroll"): the scrollbar drawn at rest in every
// scroller (the conversation, Settings, the right panel; mono dark and kyro
// light), measured from the screen; its thumb dragged to the conversation's
// real top; Home and End, Page Up, Ctrl Home and End, Ctrl ↑ and ↓ from the
// chat and from the message box; the jump buttons; older turns that come
// as the view nears the top without moving what is read; a message sent
// from the top bringing the view to the end; and a reply followed to its
// end while it streams, the jump buttons hidden.

import type { Page } from "@playwright/test";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { idle, model, shot } from "./session-lib.ts";

const para =
  "This is a paragraph of a fake reply, long enough to wrap over a few lines in the conversation's column, as a model's answer does when it explains what it found and what it will do next.";

const script: Script = {
  models: [model],
  turns: [
    { name: "turn", match: { user: "(?i)^turn" }, reply: [{ text: `Answer to: {{user}}\n\n${para}\n\n${para}\n\n- one point\n- another point\n- a third point` }] },
    { name: "stream", match: { user: "(?i)^stream" }, tps: 60, reply: [{ text: "Streaming: " }, { long: 260 }] },
    {
      name: "files",
      match: { user: "(?i)^files" },
      reply: Array.from({ length: 30 }, (_, i) => ({ tool: "write_file", args: { file_path: `notes/note-${i + 1}.txt`, content: `note ${i + 1}.` } })),
    },
    { name: "after-tool", match: { after: "tool" }, reply: [{ text: "Written." }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

const files = { "README.md": "# Demo\n" };
const LOG = '[role="log"][aria-label="Conversation"]';
const TURNS = 22;

interface Geo {
  x: number;
  y: number;
  w: number;
  h: number;
  st: number;
  sh: number;
  ch: number;
  earlier: number;
  users: number;
}

async function geo(page: Page, sel = LOG): Promise<Geo> {
  return await page.evaluate((sel) => {
    const el = document.querySelector(sel) as HTMLElement;
    const r = el.getBoundingClientRect();
    return {
      x: r.left,
      y: r.top,
      w: r.width,
      h: r.height,
      st: Math.round(el.scrollTop),
      sh: el.scrollHeight,
      ch: el.clientHeight,
      earlier: [...el.querySelectorAll("button.earlier")].filter((b) => /Show/.test((b as HTMLElement).innerText)).length,
      users: el.querySelectorAll('[data-kind="user_message"]').length,
    };
  }, sel);
}

/** The scrollbar as drawn: the scroller's right `bar` px, the rows that are not its background, and the thumb's colour. */
async function strip(page: Page, b: { x: number; y: number; w: number; h: number }, bar = 12) {
  const buf = await page.screenshot({ clip: { x: Math.floor(b.x + b.w - bar), y: Math.floor(b.y), width: bar, height: Math.floor(b.h) } });
  return await page.evaluate(async (b64) => {
    const bin = atob(b64);
    const u = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) u[i] = bin.charCodeAt(i);
    const bmp = await createImageBitmap(new Blob([u], { type: "image/png" }));
    const c = new OffscreenCanvas(bmp.width, bmp.height);
    const g = c.getContext("2d")!;
    g.drawImage(bmp, 0, 0);
    const d = g.getImageData(0, 0, bmp.width, bmp.height).data;
    const key = (i: number) => `${d[i]},${d[i + 1]},${d[i + 2]}`;
    const counts = new Map<string, number>();
    for (let i = 0; i < d.length; i += 4) counts.set(key(i), (counts.get(key(i)) ?? 0) + 1);
    const sorted = [...counts.entries()].sort((a, b) => b[1] - a[1]);
    const bg = sorted[0][0];
    const lum = (k: string) => {
      const [r, g2, b2] = k.split(",").map((v) => {
        const s = +v / 255;
        return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r + 0.7152 * g2 + 0.0722 * b2;
    };
    const ratio = (a: string, b: string) => (Math.max(lum(a), lum(b)) + 0.05) / (Math.min(lum(a), lum(b)) + 0.05);
    // the thumb's rows: a pixel that stands out from the track (a shadow
    // or an edge's anti-aliasing at 1.0x does not)
    let rows = 0;
    let from = -1;
    let to = -1;
    const thumb = new Map<string, number>();
    for (let y = 0; y < bmp.height; y++) {
      let hit = false;
      for (let x = 0; x < bmp.width; x++) {
        const k = key((y * bmp.width + x) * 4);
        if (k !== bg && ratio(k, bg) >= 1.5) {
          hit = true;
          thumb.set(k, (thumb.get(k) ?? 0) + 1);
        }
      }
      if (hit) {
        rows++;
        if (from < 0) from = y;
        to = y;
      }
    }
    const top = [...thumb.entries()].sort((a, b) => b[1] - a[1])[0]?.[0];
    const contrast = top ? ratio(top, bg) : 1;
    return { rows, from, to, scale: devicePixelRatio, contrast: Math.round(contrast * 100) / 100 };
  }, buf.toString("base64"));
}

/** Where the composer is: the pointer rests there, away from every scroller. */
async function away(app: App): Promise<void> {
  const b = (await app.composer().boundingBox())!;
  await app.page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
  await app.page.waitForTimeout(300);
}

/** A user message's top, from the conversation's top (px). */
async function messageTop(page: Page, text: string): Promise<number | null> {
  return await page.evaluate(
    ([sel, t]) => {
      const log = document.querySelector(sel) as HTMLElement;
      const el = [...log.querySelectorAll<HTMLElement>('[data-kind="user_message"]')].find((m) => (m.textContent ?? "").trim().startsWith(t));
      return el ? Math.round(el.getBoundingClientRect().top - log.getBoundingClientRect().top) : null;
    },
    [LOG, text] as const,
  );
}

const atEnd = (g: Geo) => g.sh - g.st - g.ch < 4;

async function jumpsShown(page: Page): Promise<boolean> {
  return await page.evaluate(() => {
    const j = document.querySelector(".jumps") as HTMLElement | null;
    return !!j && getComputedStyle(j).opacity === "1";
  });
}

async function longChat(app: App, id: string): Promise<void> {
  for (let i = 1; i <= TURNS; i++) {
    await app.sendMessage(`turn ${i}: tell me about part ${i}`);
    await app.waitForText(`Answer to: turn ${i}:`, 60_000);
    await idle(app, id);
  }
  await app.page.waitForTimeout(500);
}

test("a long chat: the bar drawn at rest, dragged to the real top; Home, End, Page Up, Ctrl ↑ ↓ from the chat and the message box; the jump buttons; sending from the top; a streamed reply followed", async ({ launch }) => {
  test.setTimeout(6 * 60_000);
  const app = await launch({ script, files, prefs: { theme: "dark", palette: "mono", motion: "full", fontSize: 14, thinking: "collapsed" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await longChat(app, id);

  // The bar at rest, the pointer on the message box: drawn, 3:1 or more, at least 40 px.
  await away(app);
  let g = await geo(page);
  expect(g.sh).toBeGreaterThan(3 * g.ch);
  expect(g.earlier).toBe(1);
  const rest = await strip(page, g);
  expect(rest.rows / rest.scale).toBeGreaterThanOrEqual(40 - 1);
  expect(rest.contrast).toBeGreaterThanOrEqual(3);
  // at the end: the thumb at the track's foot, and no jump buttons while the pointer is away
  expect(rest.to).toBeGreaterThan((g.h - 20) * rest.scale);
  expect(await jumpsShown(page)).toBe(false);
  await shot(app, "scroll-01-bar-at-rest");

  // Over the chat: the jump buttons.
  await page.mouse.move(g.x + g.w / 2, g.y + g.h / 2);
  await expect.poll(() => jumpsShown(page)).toBe(true);
  await shot(app, "scroll-02-jump-buttons");

  // Dragging the thumb to the top goes on to the conversation's real top:
  // the turns not in the page come as the view nears it.
  for (let n = 0; n < 4; n++) {
    g = await geo(page);
    if (g.st === 0 && g.earlier === 0) break;
    const s = await strip(page, g);
    const ty = g.y + (s.from + s.to) / 2 / s.scale;
    const tx = g.x + g.w - 6;
    await page.mouse.move(tx, ty);
    await page.mouse.down();
    await page.mouse.move(tx, g.y - 40, { steps: 8 });
    await page.mouse.up();
    await page.waitForTimeout(500);
  }
  g = await geo(page);
  expect(g.earlier).toBe(0);
  expect(g.st).toBe(0);
  expect(g.users).toBe(TURNS);
  expect(await messageTop(page, "turn 1:")).not.toBeNull();
  expect(await messageTop(page, "turn 1:")).toBeLessThan(g.ch);
  await shot(app, "scroll-03-dragged-to-the-top");

  // The chat focused (a click in its margin): End, Home, Page Up.
  await page.mouse.click(g.x + 20, g.y + g.h / 2);
  await page.keyboard.press("End");
  await expect.poll(async () => atEnd(await geo(page))).toBe(true);
  await page.keyboard.press("Home");
  await expect.poll(async () => (await geo(page)).st).toBe(0);
  await page.keyboard.press("End");
  await expect.poll(async () => atEnd(await geo(page))).toBe(true);
  const end = (await geo(page)).st;
  await page.keyboard.press("PageUp");
  await expect.poll(async () => end - (await geo(page)).st).toBeGreaterThan(0.7 * g.ch);

  // From the message box: Page Up, Ctrl Home, Ctrl End (the box is empty).
  await page.keyboard.press("End");
  await app.composer().click();
  await expect.poll(async () => atEnd(await geo(page))).toBe(true);
  await page.keyboard.press("PageUp");
  await expect.poll(async () => end - (await geo(page)).st).toBeGreaterThan(0.7 * g.ch);
  await page.keyboard.press("Control+Home");
  await expect.poll(async () => (await geo(page)).st).toBe(0);
  await page.keyboard.press("Control+End");
  await expect.poll(async () => atEnd(await geo(page))).toBe(true);
  // a draft keeps its keys: Ctrl Home moves its caret first
  await app.composer().fill("a draft");
  await page.keyboard.press("Control+Home");
  await page.waitForTimeout(300);
  expect(atEnd(await geo(page))).toBe(true);
  expect(await app.composer().evaluate((el) => (el as HTMLTextAreaElement).selectionStart)).toBe(0);
  await app.composer().fill("");

  // Ctrl ↑ and ↓ from the box: your previous message (the last one above
  // the view's top), the one before it, and the next one again, each
  // brought 12 px under the view's top.
  const above = await page.evaluate((sel) => {
    const log = document.querySelector(sel) as HTMLElement;
    const top = log.getBoundingClientRect().top;
    const all = [...log.querySelectorAll<HTMLElement>('[data-kind="user_message"]')].filter((m) => m.getBoundingClientRect().top - top < 8);
    return Number(/^turn (\d+):/.exec((all.at(-1)!.textContent ?? "").trim())![1]);
  }, LOG);
  expect(above).toBeGreaterThan(TURNS - 3);
  const under = async (n: number) => Math.abs(((await messageTop(page, `turn ${n}:`)) ?? 999) - 12);
  await page.keyboard.press("Control+ArrowUp");
  await expect.poll(() => under(above)).toBeLessThanOrEqual(6);
  await page.keyboard.press("Control+ArrowUp");
  await expect.poll(() => under(above - 1)).toBeLessThanOrEqual(6);
  await page.keyboard.press("Control+ArrowDown");
  await expect.poll(() => under(above)).toBeLessThanOrEqual(6);
  // away from the end: the jump buttons show with the pointer away too
  await away(app);
  await expect.poll(() => jumpsShown(page)).toBe(true);
  await shot(app, "scroll-04-previous-message");

  // The jump buttons: the start, your previous message, the latest.
  await page.getByRole("button", { name: "The conversation's start" }).click();
  await expect.poll(async () => (await geo(page)).st).toBe(0);
  await page.getByRole("button", { name: "Your next message" }).click();
  await expect.poll(async () => Math.abs(((await messageTop(page, "turn 2:")) ?? 999) - 12)).toBeLessThanOrEqual(6);
  await page.getByRole("button", { name: "The latest" }).click();
  await expect.poll(async () => atEnd(await geo(page))).toBe(true);

  // Older turns come as the view nears the top, and what is read stays put:
  // a new session and back shows the newest 16 turns again.
  await page.keyboard.press("Control+n");
  await expect.poll(async () => (await app.sessions()).length).toBe(2);
  await page.locator(".srow button.session").filter({ hasNotText: "New session" }).first().click();
  await expect.poll(async () => (await geo(page)).earlier).toBe(1);
  await expect.poll(async () => atEnd(await geo(page))).toBe(true);
  // Scrolled up a step at a time, as a wheel does: the message read (turn
  // 9's, among the 16 in the page) moves with each step and no more, also
  // at the step where the 6 older turns come in above it. Before, they
  // pushed it about 1,700 px down (the click on "Show 6 earlier turns" left
  // the view at its top).
  const read = "turn 9:";
  let prev = await messageTop(page, read);
  let worst = 0;
  for (let i = 0; i < 80 && (await geo(page)).users <= 16; i++) {
    await page.evaluate((sel) => {
      (document.querySelector(sel) as HTMLElement).scrollTop -= 100;
    }, LOG);
    await page.waitForTimeout(120);
    const now = await messageTop(page, read);
    if ((await geo(page)).st > 0) worst = Math.max(worst, Math.abs(now! - (prev! + 100)));
    prev = now;
  }
  g = await geo(page);
  expect(g.users).toBe(TURNS);
  expect(g.earlier).toBe(0);
  // a turn drawn at its real height as it comes into view may differ from
  // its estimate by a little; never by the turns put in above
  expect(worst).toBeLessThan(40);
  console.log("held: the read message moved at most", worst, "px off a 100 px step");
  await shot(app, "scroll-05-older-turns-kept-in-place");

  // A message sent from the top brings the view to the end, with its reply.
  await app.composer().click();
  await page.keyboard.press("Control+Home");
  await expect.poll(async () => (await geo(page)).st).toBe(0);
  await app.sendMessage(`turn ${TURNS + 1}: from the top`);
  await app.waitForText(`Answer to: turn ${TURNS + 1}:`);
  await idle(app, id);
  await expect.poll(async () => atEnd(await geo(page))).toBe(true);
  const last = await messageTop(page, `turn ${TURNS + 1}:`);
  expect(last).not.toBeNull();
  expect(last!).toBeLessThan((await geo(page)).ch);

  // A streamed reply is followed to its end; the jump buttons stay hidden (the pointer away).
  await app.sendMessage("stream a long one");
  await away(app);
  await app.waitForText("Streaming:");
  // (a sample may land between a frame's growth and the follow that comes
  // with it: a few lines off the end, never the "lines below" pill)
  const seen: { gap: number; pill: boolean; jumps: boolean }[] = [];
  for (let i = 0; i < 10; i++) {
    await page.waitForTimeout(250);
    const now = await geo(page);
    seen.push({ gap: now.sh - now.st - now.ch, pill: await page.locator("button.below").isVisible(), jumps: await jumpsShown(page) });
  }
  await idle(app, id, 60_000);
  expect(seen.filter((s) => s.gap > 90 || s.pill)).toEqual([]);
  expect(seen.some((s) => s.jumps)).toBe(false);
  expect(atEnd(await geo(page))).toBe(true);
  await shot(app, "scroll-06-streamed-to-the-end");
});

test("every scroller shows its bar at rest: Settings and the right panel in kyro light, the conversation too", async ({ launch }) => {
  const app = await launch({ script, files, settings: { mode: "auto" }, prefs: { theme: "light", palette: "kyro", motion: "full", fontSize: 14, thinking: "collapsed", rightPanel: true, rightTab: "changes" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  // more changed files than the right panel's Changes tab holds
  await app.sendMessage("files: write the notes");
  await app.waitForText("Written.", 60_000);
  await idle(app, id);
  for (let i = 1; i <= 8; i++) {
    await app.sendMessage(`turn ${i}: more`);
    await app.waitForText(`Answer to: turn ${i}:`);
    await idle(app, id);
  }

  await away(app);
  const conv = await geo(page);
  const c = await strip(page, conv);
  expect(c.rows / c.scale).toBeGreaterThanOrEqual(39);
  expect(c.contrast).toBeGreaterThanOrEqual(3);

  const panel = page.locator("#kdp-tabpanel");
  await expect(panel).toBeVisible();
  const pg = await panel.evaluate((el) => {
    const r = el.getBoundingClientRect();
    return { x: r.left, y: r.top, w: r.width, h: r.height, over: el.scrollHeight > el.clientHeight + 1, sideways: el.scrollWidth - el.clientWidth };
  });
  expect(pg.over).toBe(true);
  // its rows keep their room beside the bar: nothing scrolls sideways
  expect(pg.sideways).toBeLessThanOrEqual(1);
  const p = await strip(page, pg);
  expect(p.rows / p.scale).toBeGreaterThanOrEqual(39);
  await shot(app, "scroll-07-light-conversation-and-panel");

  await page.locator("body").click({ position: { x: 5, y: 300 } }).catch(() => undefined);
  await page.keyboard.press("Control+,");
  const main = page.locator("[data-testid=settings] main").first();
  await expect(main).toBeVisible();
  await page.waitForTimeout(800);
  const nav = (await page.getByRole("navigation", { name: "Settings sections" }).boundingBox())!;
  await page.mouse.move(nav.x + nav.width / 2, nav.y + 40);
  await page.waitForTimeout(300);
  const sg = await main.evaluate((el) => {
    const r = el.getBoundingClientRect();
    return { x: r.left, y: r.top, w: r.width, h: r.height, over: el.scrollHeight > el.clientHeight + 1 };
  });
  expect(sg.over).toBe(true);
  const s = await strip(page, sg);
  expect(s.rows / s.scale).toBeGreaterThanOrEqual(39);
  expect(s.contrast).toBeGreaterThanOrEqual(3);
  await shot(app, "scroll-08-light-settings");
});
