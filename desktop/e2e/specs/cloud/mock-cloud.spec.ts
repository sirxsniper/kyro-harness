// Kyro Cloud against the mock (the frontend in the installed Edge, headless):
// the mock's "cloud" scenario (scenarios/cloud.ts) with its files served
// here (the mock has no /kd/blob/ route: page.route gives the PNG and GIF
// fixtures and a WAV made here, never data: or blob: audio, which the
// page's rules block). A made picture decoded and opened in the viewer over
// the conversation (which stays as it is: a song plays on, the place is
// kept), an animation as its still that plays in the viewer, a song that
// loads, plays and seeks, Save a copy… with the right file for each, a
// reopened conversation's history with what its calls made (songs read
// unplayed while in view, a style that says a tag twice, a long one, an
// older song, one the window cannot play, pictures that open in the viewer
// whether the Pictures tab lists them or not, with when they were made),
// the Settings card in every state (Sign in through the console's sign-in,
// Show folder asking for the folder), the model picker's "Kyro Cloud" group
// (Sparky while on, gone once off), the sessions view's media lines, and a
// phone-narrow window with no sideways scroll; light and dark screenshots
// go to $KD_CLOUD_SHOTS.

import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import type { Page } from "@playwright/test";
import { test, expect } from "../../lib/fixtures.ts";
import { checkLoaded, checkLyrics, checkSeek, checkSong, doneRows, noSideScroll, pictureSize, shot, shotsDir, wav } from "./cloud-lib.ts";
import { escape } from "../session-lib.ts";

const fixtures = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "fixtures");
const sha = {
  picture: "c1".repeat(32),
  still: "c2".repeat(32),
  gif: "c3".repeat(32),
  song: "c4".repeat(32),
  song2: "c5".repeat(32),
  earlier: "c6".repeat(32),
  broken: "c7".repeat(32),
};
const folder = "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop\\media\\poll-app-1a2b3c4d";

async function serveBlobs(page: Page): Promise<string[]> {
  const asked: string[] = [];
  const files: Record<string, { body: Buffer; type: string }> = {
    [sha.picture]: { body: readFileSync(join(fixtures, "picture.png")), type: "image/png" },
    [sha.earlier]: { body: readFileSync(join(fixtures, "picture.png")), type: "image/png" },
    [sha.still]: { body: readFileSync(join(fixtures, "still.png")), type: "image/png" },
    [sha.gif]: { body: readFileSync(join(fixtures, "moving.gif")), type: "image/gif" },
    [sha.song]: { body: wav(2), type: "audio/wav" },
    [sha.song2]: { body: wav(2), type: "audio/wav" },
    // in the cache, but no sound the window can play
    [sha.broken]: { body: Buffer.from("this is not a sound file at all, only text bytes"), type: "audio/wav" },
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

type Seen = { saved: { blob: string; name: string }[]; opened: { path: string; how?: string }[]; commands: string[] };

async function start(page: Page, mockURL: string, theme: "light" | "dark") {
  await page.emulateMedia({ colorScheme: theme });
  const asked = await serveBlobs(page);
  await page.goto(mockURL);
  await expect(page.getByRole("textbox").first()).toBeVisible({ timeout: 20_000 });
  // What the page asks the backend: Save a copy…, the files it opens, the session commands it sends.
  await page.evaluate(() => {
    type B = { saveBlob: (r: unknown) => Promise<string>; openPath: (r: unknown) => Promise<void>; command: (id: string, c: { type: string }) => Promise<void> };
    const app = (window as unknown as { kdApp: { backend: B } }).kdApp;
    const w = window as unknown as { seen: Seen };
    w.seen = { saved: [], opened: [], commands: [] };
    const save = app.backend.saveBlob.bind(app.backend);
    app.backend.saveBlob = (r) => (w.seen.saved.push(r as never), save(r));
    const open = app.backend.openPath.bind(app.backend);
    app.backend.openPath = (r) => (w.seen.opened.push(r as never), open(r));
    const command = app.backend.command.bind(app.backend);
    app.backend.command = (id, c) => (w.seen.commands.push(c.type), command(id, c));
  });
  return asked;
}

const seen = (page: Page) => page.evaluate(() => (window as unknown as { seen: Seen }).seen);

async function send(page: Page, text: string) {
  const box = page.getByRole("textbox").first();
  await box.fill(text);
  await box.press("Enter");
}

/** The conversation's scroller: where it is read, and that it is the same element (not drawn again). */
async function marked(page: Page): Promise<{ top: number; same: boolean }> {
  return page.locator("[role=log][aria-label=Conversation]").evaluate((el: HTMLElement) => {
    const same = el.dataset.kdMark === "1";
    el.dataset.kdMark = "1";
    return { top: el.scrollTop, same };
  });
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
    // the song: loads unplayed, about 2 s, plays muted, seeks; the lyrics unfold
    const card = doneRows(page, /^Song$/).first().locator("[data-kind=song]");
    await expect(card).toContainText("Harbour Lights");
    await expect(card).toContainText("Personal use only · made with Kyro Cloud");
    const audio = card.locator("audio[data-kind=song-audio]");
    await checkLoaded(audio, 1.5, 3);
    await checkSong(audio, 1.5, 3);
    await checkSeek(audio);
    await checkLyrics(card, /Harbour lights, harbour lights/);
    // the live one says what it does; the refused one why
    const live = page.locator("[data-kind=tool_call][data-status=running]");
    await expect(live.locator(".progress")).toContainText("Making the song · 0:41");
    await expect(page.locator("[data-kind=tool_call][data-status=error]")).toContainText("Kyro Cloud is switched off for your account.");
    await pic.scrollIntoViewIfNeeded();
    await shot(page, dir, `mock-cloud-conversation-${theme}`);

    // Save a copy…: the picture's file, the song's, the animation's GIF (not its still)
    await pic.getByRole("button", { name: "Save a copy…" }).click();
    await card.getByRole("button", { name: /^Save a copy of / }).click();
    await anim.getByRole("button", { name: "Save a copy…" }).click();
    await expect.poll(async () => (await seen(page)).saved.length).toBe(3);
    const saved = (await seen(page)).saved;
    expect(saved[0]).toEqual({ blob: sha.picture, name: "2026-12-28-153012-lighthouse-at-dusk.png" });
    expect(saved[1]).toEqual({ blob: sha.song, name: "2026-12-28-153512-harbour-lights.wav" });
    expect(saved[2]).toEqual({ blob: sha.gif, name: "2026-12-28-153200-lighthouse-keeper.gif" });
    await expect(page.getByText(/Saved to C:\\Users\\you\\Music\\2026-12-28-153200-lighthouse-keeper\.gif/)).toBeVisible();

    // the viewer opens over the conversation: the animation plays (its GIF), with Save a copy…; the song playing
    // under it plays on, and closing it leaves the conversation where it was
    await audio.evaluate(async (a: HTMLAudioElement) => {
      a.muted = true;
      a.loop = true;
      a.dataset.kdMark = "1";
      await a.play();
    });
    await anim.scrollIntoViewIfNeeded();
    const before = await marked(page);
    await anim.locator(".pics .pic").click();
    const lb = page.getByRole("dialog", { name: "Picture viewer" });
    await expect(lb).toBeVisible();
    await expect(page.getByRole("region", { name: "Pictures" })).toHaveCount(0); // not the Pictures view in the conversation's place
    const shown = await pictureSize(lb.locator(".stage img"));
    expect(shown.src).toBe(`/kd/blob/${sha.gif}?type=image/gif`);
    await expect(lb.getByRole("button", { name: "Save a copy…" })).toBeVisible();
    await expect(lb).toContainText("Kyro Cloud");
    expect(await audio.evaluate((a: HTMLAudioElement) => a.dataset.kdMark === "1" && !a.paused), "the song plays on under the viewer").toBe(true);
    await shot(page, dir, `mock-cloud-lightbox-${theme}`);
    await page.keyboard.press("Escape");
    await expect(lb).toBeHidden();
    const after = await marked(page);
    expect(after.same, "the conversation was not drawn again").toBe(true);
    expect(Math.abs(after.top - before.top), "the conversation stays where it was read").toBeLessThanOrEqual(2);
    expect(await audio.evaluate((a: HTMLAudioElement) => a.dataset.kdMark === "1" && !a.paused)).toBe(true);
    await audio.evaluate((a: HTMLAudioElement) => {
      a.pause();
      a.loop = false;
    });

    // a reopened conversation's history: earlier first, then the turns' pictures and songs, a song gone
    await send(page, "cloud history");
    const hist = page.locator("[data-kind=history]");
    await expect(hist.locator("[data-kind=earlier_media]")).toContainText("Earlier in this conversation");
    expect((await pictureSize(hist.locator("[data-kind=earlier_media] img"))).src).toBe("/kd/blob/" + sha.earlier);
    await expect(hist).toContainText("The song file is no longer at");
    // a song in view reads its file's head unplayed (its length shows); its style's repeated tag is one tag
    const harbour = hist.locator("[data-kind=song]", { hasText: "Harbour Lights" });
    await checkLoaded(harbour.locator("audio"), 1.5, 3);
    await expect(harbour.locator(".kd-chip")).toHaveText(["acoustic", "calm"]);
    await checkSong(harbour.locator("audio"), 1.5, 3);
    // an older song is named with Open file; one the window cannot play says so
    const older = hist.locator("[data-kind=song]", { hasText: "First Song" });
    await expect(older).toContainText("Older song: Open file");
    await older.getByRole("button", { name: "Open file" }).click();
    await expect.poll(async () => (await seen(page)).opened.at(-1)).toMatchObject({ path: folder + "\\2026-11-02-080000-first-song.mp3", how: "default" });
    const stat = hist.locator("[data-kind=song]", { hasText: "Static" });
    await stat.scrollIntoViewIfNeeded();
    await expect(stat).toContainText("Kyro Desktop cannot play this file.", { timeout: 20_000 });
    await expect(stat.getByRole("button", { name: "Open file" })).toBeVisible();
    await hist.scrollIntoViewIfNeeded();
    await page.waitForTimeout(500); // the "lines below" pill's fade settles
    await shot(page, dir, `mock-cloud-history-${theme}`);

    // the history's pictures open in the viewer over the conversation: the turn's among the session's pictures (the
    // Pictures tab's, from turn 1), the earlier one (not in the tab, as past its newest 60) on its own, with when it
    // was made (three days ago, never "just now")
    const turnPic = hist.locator(".hturn").filter({ hasText: "lighthouse at dusk" }).locator(".hpic");
    await turnPic.scrollIntoViewIfNeeded();
    await marked(page);
    await turnPic.click();
    await expect(lb).toBeVisible();
    await expect(lb).toContainText(/Kyro Cloud · make_picture · turn 1/);
    await expect(lb).toContainText(/\d+ of \d+/);
    await expect(lb.locator(".stage img")).toHaveAttribute("src", "/kd/blob/" + sha.picture);
    await page.keyboard.press("Escape");
    await expect(lb).toBeHidden();
    const early = hist.locator("[data-kind=earlier_media] .hpic");
    await early.scrollIntoViewIfNeeded();
    const at = await marked(page);
    await early.click();
    await expect(lb).toBeVisible();
    await expect(lb).toContainText("1 of 1");
    await expect(lb).toContainText(/Kyro Cloud · make_picture · earlier in this conversation/);
    await expect(lb).toContainText("3d ago");
    expect((await pictureSize(lb.locator(".stage img"))).src).toBe("/kd/blob/" + sha.earlier);
    await expect(page.getByRole("region", { name: "Pictures" })).toHaveCount(0);
    await shot(page, dir, `mock-cloud-history-viewer-${theme}`);
    await page.keyboard.press("Escape");
    await expect(lb).toBeHidden();
    const back = await marked(page);
    expect(back.same && Math.abs(back.top - at.top) <= 2, "the history is where it was read").toBe(true);
    expect(errors).toEqual([]);
  });
}

test("the Settings card in every Kyro Cloud state, Sign in and Show folder, and a phone-narrow window", async ({ page, mockURL }, testInfo) => {
  const dir = shotsDir(testInfo.outputPath("cloud"));
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(String(e)));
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
        // the list read (the Kyro console and OpenAI), not its placeholder
        await expect(models.locator(".card.servers .item.srv")).toHaveCount(2);
        await expect(models.locator(".card.servers")).toContainText(/Kyro[\s\S]*kyro\.skynest\.uk[\s\S]*OpenAI/);
        await card.scrollIntoViewIfNeeded();
        await shot(page, dir, `mock-cloud-settings-${st}`);
      }
    }
    await page.keyboard.press("Escape");
    await expect(models).toBeHidden();
  }

  // Sign in on the card: the console's sign-in (its code box), then Kyro Cloud is on
  await send(page, "cloud state signed_out");
  await page.keyboard.press("Control+,");
  const models = page.locator("section#set-models");
  const card = models.locator("[data-kind=kyro-cloud]");
  await card.getByRole("button", { name: "Sign in" }).click();
  const box = page.getByRole("dialog", { name: "Sign in to your Kyro console" });
  await expect(box).toBeVisible();
  await expect(box).toContainText("ABCD-EFGH");
  await shot(page, dir, "mock-cloud-sign-in");
  await expect(box).toBeHidden({ timeout: 10_000 });
  await expect(card).toContainText(want.on);
  await expect(page.getByRole("dialog", { name: /Default mode/ })).toHaveCount(0);

  // Show folder: Kyro is asked for the folder (made when nothing was saved yet), then the file manager shows it
  await card.getByRole("button", { name: "Show folder" }).click();
  await expect.poll(async () => (await seen(page)).opened.at(-1)).toMatchObject({ path: folder, how: "reveal" });
  expect((await seen(page)).commands).toContain("desktop.cloud_folder");
  await expect(card.locator(".saved.error")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(models).toBeHidden();

  expect(errors).toEqual([]);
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
  // a phone-narrow window: no sideways scroll in the page or the conversation, the song cards and their tags fit
  // (a long style shortens with …)
  await send(page, "cloud");
  await expect(page.locator("[data-kind=song]").first()).toBeVisible({ timeout: 20_000 });
  await send(page, "cloud history");
  const rain = page.locator("[data-kind=song]", { hasText: "Rain Room" });
  await expect(rain).toBeVisible({ timeout: 20_000 });
  await page.setViewportSize({ width: 390, height: 844 });
  await rain.scrollIntoViewIfNeeded();
  await noSideScroll(page);
  for (const c of await page.locator("[data-kind=song]").all()) {
    const b = await c.boundingBox();
    expect(b!.x + b!.width).toBeLessThanOrEqual(391);
  }
  await expect(rain.locator(".kd-chip")).toHaveAttribute("title", "dreamy lofi hip hop with soft felt piano and gentle rain in the background");
  await shot(page, dir, "mock-cloud-phone");
  // (the Options popover under the flyout may say "Invalid to show a popover during another show operation": the
  // status bar's, not Kyro Cloud's)
  expect(errors.filter((e) => !/showPopover/.test(e))).toEqual([]);
});

test("the sessions view lists what a saved conversation's calls made, with Open and Show in folder", async ({ page, mockURL }, testInfo) => {
  const dir = shotsDir(testInfo.outputPath("cloud"));
  await start(page, mockURL, "dark");
  await page.keyboard.press("Control+h");
  const view = page.getByRole("region", { name: /sessions/i }).first();
  await expect(view.getByRole("option").first()).toBeVisible({ timeout: 20_000 });
  await view.getByRole("option", { name: /Fix the login redirect/ }).click();
  const song = view.locator(".mmedia", { hasText: "Night Mode" });
  await expect(song).toContainText("Night Mode · 2:00"); // 119.6 s, never 1:60
  await expect(view.locator(".mmedia", { hasText: "A toggle icon" })).toBeVisible();
  await song.getByRole("button", { name: "Open" }).click();
  await expect.poll(async () => (await seen(page)).opened.at(-1)).toMatchObject({ path: "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop\\media\\kyro-console\\2026-12-26-011000-night-mode.mp3", how: "default" });
  await song.getByRole("button", { name: "Show in folder" }).click();
  await expect.poll(async () => (await seen(page)).opened.at(-1)).toMatchObject({ how: "reveal" });
  await shot(page, dir, "mock-cloud-sessions");
});
