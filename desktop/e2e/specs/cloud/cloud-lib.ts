// Shared by the Kyro Cloud specs (mock-cloud.spec.ts, app-cloud.spec.ts,
// live/live-cloud.spec.ts): what a picture, an animation and a song Kyro
// Cloud made must look like in the conversation, checked in the page (the
// picture decoded, the player loaded, played muted, seeking), a WAV made
// here for the mock, and where the screenshots go.

import { mkdirSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { expect } from "../../lib/fixtures.ts";

/** Where the screenshots go: $KD_CLOUD_SHOTS, else the test's own folder. */
export function shotsDir(fallback: string): string {
  const d = process.env.KD_CLOUD_SHOTS || fallback;
  mkdirSync(d, { recursive: true });
  return d;
}

/** A screenshot of the page, named. */
export async function shot(page: Page, dir: string, name: string): Promise<void> {
  await page.screenshot({ path: join(dir, name + ".png"), timeout: 20_000 });
}

/** A WAV of seconds of a tone (440 Hz), 16-bit mono at 8 kHz: the mock's song, and the resource probe's. */
export function wav(seconds = 2, rate = 8000, freq = 440): Buffer {
  const n = Math.round(seconds * rate);
  const data = Buffer.alloc(n * 2);
  for (let i = 0; i < n; i++) data.writeInt16LE(Math.round(8000 * Math.sin((2 * Math.PI * freq * i) / rate)), i * 2);
  const h = Buffer.alloc(44);
  h.write("RIFF", 0);
  h.writeUInt32LE(36 + data.length, 4);
  h.write("WAVEfmt ", 8);
  h.writeUInt32LE(16, 16);
  h.writeUInt16LE(1, 20);
  h.writeUInt16LE(1, 22);
  h.writeUInt32LE(rate, 24);
  h.writeUInt32LE(rate * 2, 28);
  h.writeUInt16LE(2, 32);
  h.writeUInt16LE(16, 34);
  h.write("data", 36);
  h.writeUInt32LE(data.length, 40);
  return Buffer.concat([h, data]);
}

/** The done rows of a tool, newest last. */
export function doneRows(page: Page, tool?: RegExp): Locator {
  const rows = page.locator("[data-kind=tool_call][data-status=done]");
  return tool ? rows.filter({ has: page.locator(".label", { hasText: tool }) }) : rows;
}

/** A picture in the page, decoded: its natural size. */
export async function pictureSize(img: Locator): Promise<{ w: number; h: number; src: string }> {
  await img.scrollIntoViewIfNeeded();
  await expect.poll(async () => img.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0), { timeout: 20_000 }).toBe(true);
  return img.evaluate((el: HTMLImageElement) => ({ w: el.naturalWidth, h: el.naturalHeight, src: el.getAttribute("src") ?? "" }));
}

/** The picture of a row is shown from the window's cache, decoded, at least min pixels wide. */
export async function checkPicture(row: Locator, min: number): Promise<string> {
  const img = row.locator(".pics img");
  await expect(img).toHaveCount(1);
  const p = await pictureSize(img.first());
  expect(p.w).toBeGreaterThanOrEqual(min);
  expect(p.src).toMatch(/^\/kd\/blob\/[0-9a-f]{64}/);
  return p.src.slice("/kd/blob/".length, "/kd/blob/".length + 64);
}

/** A song's player in view has read its file's head without being played (preload metadata; a history's once its
 * card is in view): its length between lo and hi seconds. */
export async function checkLoaded(audio: Locator, lo: number, hi: number): Promise<void> {
  await audio.scrollIntoViewIfNeeded();
  await expect.poll(async () => audio.evaluate((a: HTMLAudioElement) => a.readyState), { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
  const r = await audio.evaluate((a: HTMLAudioElement) => ({ d: a.duration, paused: a.paused, t: a.currentTime, preload: a.preload }));
  expect(r.preload).toBe("metadata");
  expect(r.paused && r.t === 0, "read without being played").toBe(true);
  expect(r.d).toBeGreaterThanOrEqual(lo);
  expect(r.d).toBeLessThanOrEqual(hi);
}

/** A song's player: loaded (its length between lo and hi seconds), and it plays muted for 1 s. A player that has not
 * read its file yet (preload none: a history's far from view) is played first, then its length read. */
export async function checkSong(audio: Locator, lo: number, hi: number): Promise<void> {
  await audio.scrollIntoViewIfNeeded();
  if ((await audio.getAttribute("preload")) !== "none") {
    await expect.poll(async () => audio.evaluate((a: HTMLAudioElement) => a.readyState), { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
  }
  await audio.evaluate(async (a: HTMLAudioElement) => {
    a.muted = true;
    a.currentTime = 0;
    await a.play();
    await new Promise((r) => setTimeout(r, 1000));
    a.pause();
  });
  expect(await audio.evaluate((a: HTMLAudioElement) => a.readyState)).toBeGreaterThanOrEqual(1);
  const d = await audio.evaluate((a: HTMLAudioElement) => a.duration);
  expect(d).toBeGreaterThanOrEqual(lo);
  expect(d).toBeLessThanOrEqual(hi);
  expect(await audio.evaluate((a: HTMLAudioElement) => a.currentTime)).toBeGreaterThan(0.3);
}

/** Seeking: the player says it can seek past 1 s, and a seek to 1.0 lands there. */
export async function checkSeek(audio: Locator): Promise<{ seekable: number; at: number }> {
  const r = await audio.evaluate(
    (a: HTMLAudioElement) =>
      new Promise<{ seekable: number; at: number }>((done) => {
        const end = a.seekable.length ? a.seekable.end(0) : 0;
        const t = setTimeout(() => done({ seekable: end, at: a.currentTime }), 5000);
        a.addEventListener("seeked", () => (clearTimeout(t), done({ seekable: end, at: a.currentTime })), { once: true });
        a.currentTime = 1.0;
      }),
  );
  expect(r.seekable, "the player can seek (Range through the window's files)").toBeGreaterThan(1);
  expect(Math.abs(r.at - 1.0)).toBeLessThan(0.15);
  return r;
}

/** The song card's Lyrics fold shows text. */
export async function checkLyrics(card: Locator, has: RegExp): Promise<void> {
  await card.getByRole("button", { name: /^Lyrics of / }).click();
  await expect(card.locator("pre.lyrics")).toContainText(has);
}

/** No sideways scroll in the page, nor in the conversation's own scroller (a card wider than the column scrolls it,
 * not the page), and every song card's tags inside its card. */
export async function noSideScroll(page: Page): Promise<void> {
  const r = await page.evaluate(() => {
    const log = document.querySelector<HTMLElement>("[role=log][aria-label=Conversation]");
    const out: string[] = [];
    for (const card of document.querySelectorAll<HTMLElement>("[data-kind=song]")) {
      const c = card.getBoundingClientRect();
      for (const chip of card.querySelectorAll<HTMLElement>(".kd-chip")) {
        const b = chip.getBoundingClientRect();
        if (b.right > c.right + 1 || b.left < c.left - 1) out.push(`${chip.textContent?.trim()}: ${Math.round(b.width)} px in a ${Math.round(c.width)} px card`);
      }
    }
    // what runs past the conversation's right edge, the outermost first (said when it scrolls sideways)
    const wide: string[] = [];
    if (log) {
      const edge = log.getBoundingClientRect().right;
      for (const el of log.querySelectorAll<HTMLElement>("*")) {
        if (wide.length >= 6) break;
        const b = el.getBoundingClientRect();
        if (b.width > 0 && b.right > edge + 1 && !el.parentElement?.closest("[data-wide]")) {
          el.dataset.wide = "1";
          const at = [el, el.parentElement, el.parentElement?.parentElement].filter(Boolean).map((x) => `${x!.tagName.toLowerCase()}.${[...x!.classList].join(".")}`);
          const own = el.closest("[data-kind]");
          const kind = `${own?.getAttribute("data-kind") ?? ""} "${(own?.textContent ?? "").trim().slice(0, 60)}"`;
          wide.push(`${at.join(" < ")} in ${kind}: ${Math.round(b.width)} px to ${Math.round(b.right)} (edge ${Math.round(edge)})`);
        }
      }
      for (const el of log.querySelectorAll<HTMLElement>("[data-wide]")) delete el.dataset.wide;
    }
    return { w: document.documentElement.scrollWidth, v: window.innerWidth, logW: log?.scrollWidth ?? 0, logV: log?.clientWidth ?? 0, out, wide };
  });
  expect(r.w, "the page scrolls sideways").toBeLessThanOrEqual(r.v + 1);
  expect(r.logW, "the conversation scrolls sideways: " + r.wide.join("; ")).toBeLessThanOrEqual(r.logV + 1);
  expect(r.out, "a song's tag runs out of its card").toEqual([]);
}
