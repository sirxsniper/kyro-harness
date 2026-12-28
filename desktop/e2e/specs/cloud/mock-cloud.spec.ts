// Kyro Cloud against the mock (the frontend in the installed Edge): the
// mock's "cloud" scenario (scenarios/cloud.ts) with its files served here
// (the mock has no /kd/blob/ route: page.route gives the PNG and GIF
// fixtures and a WAV made here, never data: or blob: audio, which the
// page's rules block). A made picture decoded and opened in the viewer, an
// animation as its still that plays in the viewer, a song that loads,
// plays and seeks, Save a copy… with the right file, a reopened
// conversation's history with what its calls made, the Settings card in
// every state, the model picker's "Kyro Cloud" group (Sparky while on, gone
// once off), and a phone-narrow window with no sideways scroll; light and
// dark screenshots go to $KD_CLOUD_SHOTS.

import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import type { Page } from "@playwright/test";
import { test, expect } from "../../lib/fixtures.ts";
import { checkLyrics, checkSeek, checkSong, doneRows, noSideScroll, pictureSize, shot, shotsDir, wav } from "./cloud-lib.ts";
import { escape } from "../session-lib.ts";

const fixtures = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "fixtures");
const sha = {
  picture: "c1".repeat(32),
  still: "c2".repeat(32),
  gif: "c3".repeat(32),
  song: "c4".repeat(32),
  song2: "c5".repeat(32),
  earlier: "c6".repeat(32),
};

async function serveBlobs(page: Page): Promise<string[]> {
  const asked: string[] = [];
  const files: Record<string, { body: Buffer; type: string }> = {
    [sha.picture]: { body: readFileSync(join(fixtures, "picture.png")), type: "image/png" },
    [sha.earlier]: { body: readFileSync(join(fixtures, "picture.png")), type: "image/png" },
    [sha.still]: { body: readFileSync(join(fixtures, "still.png")), type: "image/png" },
    [sha.gif]: { body: readFileSync(join(fixtures, "moving.gif")), type: "image/gif" },
    [sha.song]: { body: wav(2), type: "audio/wav" },
    [sha.song2]: { body: wav(2), type: "audio/wav" },
  };
  await page.route("**/kd/blob/**", async (route) => {
    const u = new URL(route.request().url());
    const id = u.pathname.split("/").pop() ?? "";
    asked.push(id);
    const f = files[id];
    if (!f) return route.fulfill({ status: 404, body: "" });
    const range = /bytes=(\d+)-(\d*)/.exec(route.request().headers()["range"] ?? "");
    if (range) {
      const a = Number(range[1]);
      const b = range[2] ? Number(range[2]) : f.body.length - 1;
      return route.fulfill({
        status: 206,
        headers: { "Content-Type": f.type, "Content-Range": `bytes ${a}-${b}/${f.body.length}`, "Accept-Ranges": "bytes", "Content-Length": String(b - a + 1) },
        body: f.body.subarray(a, b + 1),
      });
    }
    return route.fulfill({ status: 200, headers: { "Content-Type": f.type, "Accept-Ranges": "bytes" }, body: f.body });
  });
  return asked;
}

async function start(page: Page, mockURL: string, theme: "light" | "dark") {
  await page.emulateMedia({ colorScheme: theme });
  const asked = await serveBlobs(page);
  await page.goto(mockURL);
  await expect(page.getByRole("textbox").first()).toBeVisible({ timeout: 20_000 });
  await page.evaluate(() => {
    const app = (window as unknown as { kdApp: { backend: { saveBlob: (r: unknown) => Promise<string> } } }).kdApp;
    const w = window as unknown as { saved: unknown[] };
    w.saved = [];
    const real = app.backend.saveBlob.bind(app.backend);
    app.backend.saveBlob = (r) => (w.saved.push(r), real(r));
  });
  return asked;
}

async function send(page: Page, text: string) {
  const box = page.getByRole("textbox").first();
  await box.fill(text);
  await box.press("Enter");
}

for (const theme of ["dark", "light"] as const) {
  test(`Kyro Cloud's picture, animation and song in the conversation (${theme})`, async ({ page, mockURL }, testInfo) => {
    const dir = shotsDir(testInfo.outputPath("cloud"));
    const errors: string[] = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    await start(page, mockURL, theme);
    await send(page, "cloud");
    await expect(page.locator("[data-kind=tool_call]")).toHaveCount(5, { timeout: 20_000 });

    // the picture: decoded, from /kd/blob
    const pic = doneRows(page, /^Picture$/).first();
    const p = await pictureSize(pic.locator(".pics img"));
    expect(p.w).toBeGreaterThan(0);
    expect(p.src).toBe("/kd/blob/" + sha.picture);
    await expect(pic.getByRole("button", { name: "Save a copy…" })).toBeVisible();
    await expect(pic.getByRole("button", { name: "Show in folder" })).toBeVisible();

    // the animation: its still with the "moving" badge here; the viewer plays the GIF
    const anim = doneRows(page, /^Retouch$/).first();
    await expect(anim.locator(".badge")).toHaveText("▶ moving");
    expect((await pictureSize(anim.locator(".pics img"))).src).toBe("/kd/blob/" + sha.still);
    // the song: loads, about 2 s, plays muted, seeks; the lyrics unfold
    const card = doneRows(page, /^Song$/).first().locator("[data-kind=song]");
    await expect(card).toContainText("Harbour Lights");
    await expect(card).toContainText("Personal use only · made with Kyro Cloud");
    const audio = card.locator("audio[data-kind=song-audio]");
    await checkSong(audio, 1.5, 3);
    await checkSeek(audio);
    await checkLyrics(card, /Harbour lights, harbour lights/);
    // the live one says what it does; the refused one why
    const live = page.locator("[data-kind=tool_call][data-status=running]");
    await expect(live.locator(".progress")).toContainText("Making the song · 0:41");
    await expect(page.locator("[data-kind=tool_call][data-status=error]")).toContainText("Kyro Cloud is switched off for your account.");
    await pic.scrollIntoViewIfNeeded();
    await shot(page, dir, `mock-cloud-conversation-${theme}`);

    // Save a copy…: the song's file, the animation's GIF (not its still)
    await card.getByRole("button", { name: /^Save a copy of / }).click();
    await anim.getByRole("button", { name: "Save a copy…" }).click();
    await expect.poll(() => page.evaluate(() => (window as unknown as { saved: { blob: string; name: string }[] }).saved.length)).toBe(2);
    const saved = await page.evaluate(() => (window as unknown as { saved: { blob: string; name: string }[] }).saved);
    expect(saved[0]).toEqual({ blob: sha.song, name: "2026-12-28-153512-harbour-lights.wav" });
    expect(saved[1]).toEqual({ blob: sha.gif, name: "2026-12-28-153200-lighthouse-keeper.gif" });
    await expect(page.getByText(/Saved to C:\\Users\\you\\Music\\2026-12-28-153200-lighthouse-keeper\.gif/)).toBeVisible();

    // the viewer: the animation plays (its GIF), with Save a copy…
    await anim.locator(".pics .pic").click();
    const lb = page.getByRole("dialog", { name: "Picture viewer" });
    await expect(lb).toBeVisible();
    const shown = await pictureSize(lb.locator(".stage img"));
    expect(shown.src).toBe(`/kd/blob/${sha.gif}?type=image/gif`);
    await expect(lb.getByRole("button", { name: "Save a copy…" })).toBeVisible();
    await expect(lb).toContainText("Kyro Cloud");
    await shot(page, dir, `mock-cloud-lightbox-${theme}`);
    await page.keyboard.press("Escape");
    await expect(lb).toBeHidden();
    // closing the viewer opened from the conversation goes back to it

    // a reopened conversation's history: earlier first, then the turn's picture and song, a song gone
    await send(page, "cloud history");
    const hist = page.locator("[data-kind=history]");
    await expect(hist.locator("[data-kind=earlier_media]")).toContainText("Earlier in this conversation");
    expect((await pictureSize(hist.locator("[data-kind=earlier_media] img"))).src).toBe("/kd/blob/" + sha.earlier);
    await expect(hist).toContainText("The song file is no longer at");
    await checkSong(hist.locator("audio[data-kind=song-audio]").first(), 1.5, 3);
    await hist.scrollIntoViewIfNeeded();
    await page.waitForTimeout(500); // the "lines below" pill's fade settles
    await shot(page, dir, `mock-cloud-history-${theme}`);
    expect(errors).toEqual([]);
  });
}

test("the Settings card in every Kyro Cloud state, and a phone-narrow window", async ({ page, mockURL }, testInfo) => {
  const dir = shotsDir(testInfo.outputPath("cloud"));
  await start(page, mockURL, "dark");
  const want: Record<string, RegExp> = {
    on: /Sparky: chat, 1M context, sees pictures · pictures · songs[\s\S]*Pictures and songs are saved in[\s\S]*Songs are for personal use only\./,
    off: /Kyro Cloud is switched off for your account\. Ask the console's owner to switch it on\./,
    off_all: /Kyro Cloud is switched off on this console\./,
    signed_out: /Sign in to your Kyro console to use Kyro Cloud\./,
    key_console: /Kyro Cloud needs your Kyro account sign-in; this server uses a key\./,
    not_set_up: /Kyro Cloud is not set up on this console\./,
    unreachable: /Kyro Cloud did not answer through Kyro\./,
  };
  for (const st of [...Object.keys(want), "no_console"]) {
    await send(page, "cloud state " + st);
    await page.keyboard.press("Control+,");
    const models = page.locator("section#set-models");
    await expect(models).toBeVisible();
    const card = models.locator("[data-kind=kyro-cloud]");
    if (st === "no_console") {
      await expect(card).toHaveCount(0);
    } else {
      await expect(card).toContainText(want[st]);
      if (st === "on") await expect(card.getByRole("button", { name: "Show folder" })).toBeVisible();
      if (st === "signed_out") await expect(card.getByRole("button", { name: "Sign in" })).toBeVisible();
      if (st === "off" || st === "on" || st === "signed_out") {
        await expect(models.locator(".card.servers .item.srv").first()).toBeVisible(); // the list read, not its placeholder
        await card.scrollIntoViewIfNeeded();
        await shot(page, dir, `mock-cloud-settings-${st}`);
      }
    }
    await page.keyboard.press("Escape");
    await expect(models).toBeHidden();
  }
  // the model picker lists Sparky under Kyro Cloud while it is on, and loses the group once it is off
  for (const st of ["on", "off"] as const) {
    await send(page, "cloud state " + st);
    await page.getByRole("contentinfo", { name: "Status" }).getByRole("button").filter({ hasText: /Flash-Next|Sparky/ }).first().click();
    const fly = page.getByRole("dialog", { name: "Choose a model" });
    await expect(fly).toBeVisible();
    await expect(fly.locator(".head", { hasText: /^Kyro Cloud$/ })).toHaveCount(st === "on" ? 1 : 0);
    if (st === "on") {
      await expect(fly.getByRole("button", { name: /Sparky/ })).toBeVisible();
      await shot(page, dir, "mock-cloud-flyout");
    }
    // the flyout opened over the Options popover: Esc closes the flyout, then the popover (as app-cloud's closeFlyout,
    // hidden by hand when this page's Esc does not reach it)
    const opts = page.getByRole("dialog", { name: "Options for this session" });
    await escape(page, 2);
    if (await opts.isVisible()) await opts.evaluate((el) => (el as HTMLElement).hidePopover?.());
    await expect(opts).toBeHidden();
    await expect(fly).toBeHidden();
  }
  // a phone-narrow window: no sideways scroll, the song card fits
  await send(page, "cloud");
  await expect(page.locator("[data-kind=song]").first()).toBeVisible({ timeout: 20_000 });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.locator("[data-kind=song]").first().scrollIntoViewIfNeeded();
  await noSideScroll(page);
  const box = await page.locator("[data-kind=song]").first().boundingBox();
  expect(box!.x + box!.width).toBeLessThanOrEqual(391);
  await shot(page, dir, "mock-cloud-phone");
});
