// Kyro Cloud in the real window, end to end with real code and no real
// account (SPEC 7.3): the window (a throwaway home, the fake model server
// for its local model) and a real Kyro console on this computer
// (lib/console.ts with fakeCloud: the kyro-console checkout $KD_CONSOLE_DIR,
// its tests/fake_cloud.py in place of the service with a throwaway key,
// test accounts). Skipped without $KD_CONSOLE_DIR.
//
//  1  Show folder before any file (Kyro makes the folder), then the Kyro
//     Cloud card's Sign in: the device code, approved by the test member
//  2  the model flyout lists Sparky under "Kyro Cloud"; picked
//  3  Sparky calls make_picture, which reaches the fake service
//  4  the picture in its row (decoded, from /kd/blob), the Pictures tab, the viewer
//  4b a picture attached and changed (make_picture with it): the new one shows
//  4c an animation: its still with "▶ moving", the GIF in the viewer
//  5  a song: the player loads, plays muted, the lyrics unfold; a picture
//     opened while it plays opens over the conversation: it plays on
//  5b seeking in WebView2 (Range through the window's file server)
//  10 remote control on, then a song: the console holds the pictures, no song
//  6  the window reloaded: 4 and 5 again
//  7  quit, started again, the conversation reopened: the history shows them
//     (a thumbnail opens the viewer over it, the GIF plays, Esc leaves the
//     place as it was), the Pictures tab lists them again
//  7b the blob cache deleted: both play again; the song file changed: "no longer at"
//  9  the member switched off: a local model's make_picture says why and
//     reaches nothing, the picker loses the group, the Settings card says it
//  8  signed out (another home): no group, the card says to sign in, no make_picture offered
//
// Screenshots (kd-cloud-*.png, light and dark, the Settings card's states,
// a phone-narrow window) go to $KD_CLOUD_SHOTS (else the test's results).

import { appendFileSync, copyFileSync, existsSync, readdirSync, rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import type { Locator, Page } from "@playwright/test";
import { test, expect, type App } from "../../lib/fixtures.ts";
import { FakeModel } from "../../lib/fake.ts";
import { until } from "../../lib/env.ts";
import { consoleDir, LocalConsole } from "../../lib/console.ts";
import { openSettings } from "../settings-lib.ts";
import { catchCalls, caught } from "../session-lib.ts";
import { checkLyrics, checkPicture, checkSeek, checkSong, doneRows, noSideScroll, pictureSize, shot, shotsDir } from "./cloud-lib.ts";

const fixtures = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "fixtures");
const OFF = "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on.";

const script = {
  models: [{ id: "fake-model", context: 131072, reasoning: true }],
  tps: 200,
  turns: [
    { name: "local", match: { user: "(?i)draw with the local model" }, reply: [{ tool: "make_picture", args: { prompt: "a lighthouse drawn by the local model" } }] },
    { name: "after-picture", match: { tool: "make_picture" }, reply: [{ text: "Done: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

function settingsFor(fake: FakeModel, kc: LocalConsole) {
  return {
    mode: "auto",
    providers: [
      { name: "fake", kind: "openai", base_url: fake.url, preset: "custom" },
      { name: "kyro-local", kind: "openai", base_url: kc.base.replace("localhost", "127.0.0.1") + "/v1", preset: "kyro" },
    ],
    model: { provider: "fake", model: "fake-model" },
  };
}

/** The model picker (the status bar's model, then the flyout). */
async function flyout(page: Page) {
  const fly = page.getByRole("dialog", { name: "Choose a model" });
  if (!(await fly.isVisible().catch(() => false))) {
    await page.getByRole("contentinfo", { name: "Status" }).getByRole("button").filter({ hasText: /fake-model|Sparky/ }).first().click();
  }
  await expect(fly).toBeVisible();
  return fly;
}

/** Closes the flyout and the Options popover it opened in. */
async function closeFlyout(page: Page) {
  const opts = page.getByRole("dialog", { name: "Options for this session" });
  const fly = page.getByRole("dialog", { name: "Choose a model" });
  const shown = async () => (await opts.isVisible().catch(() => false)) || (await fly.isVisible().catch(() => false));
  for (let i = 0; i < 3 && (await shown()); i++) {
    await page.keyboard.press("Escape");
    await page.waitForTimeout(800);
  }
  if (await shown()) await opts.evaluate((el) => (el as HTMLElement).hidePopover?.()).catch(() => undefined);
  await expect(opts).toBeHidden();
  await expect(fly).toBeHidden();
}

async function control(app: App, sid: string, name: string): Promise<unknown> {
  return (await app.transcript(sid)).state.controls?.find((c: any) => c.name === name)?.value;
}

async function cloudState(app: App, sid: string): Promise<any> {
  return (await app.transcript(sid)).state.desktop?.cloud;
}

async function idle(app: App, sid: string) {
  await until("the session idle", async () => (await app.transcript(sid)).state.status?.state === "idle", 120_000, 200);
}

/** Settings › Models and servers with its servers' rows drawn (the list comes from the session a moment after the card). */
async function serversShown(models: Locator) {
  const servers = models.locator(".card.servers");
  await expect(servers.locator(".skeleton")).toHaveCount(0, { timeout: 30_000 });
  await expect(servers.locator(".item.srv")).not.toHaveCount(0);
}

/** The newest tool row of a label, once done. */
async function doneRow(page: Page, label: RegExp, n = 1) {
  const rows = doneRows(page, label);
  try {
    await expect.poll(() => rows.count(), { timeout: 120_000 }).toBeGreaterThanOrEqual(n);
  } catch (e) {
    await page.screenshot({ path: join(process.env.KD_CLOUD_SHOTS || ".", `debug-${String(label).replace(/\W+/g, "")}-${n}.png`) }).catch(() => undefined);
    throw e;
  }
  return rows.nth(n - 1);
}

test.describe("Kyro Cloud in the real window", () => {
  test.skip(!consoleDir(), "set KD_CONSOLE_DIR to a kyro-console checkout to run it");
  test.setTimeout(20 * 60_000);
  test.use({ actionTimeout: 30_000 }); // a click never waits for ever

  test("pictures, a change, an animation and songs: shown, played, kept; switched off; signed out", async ({ launch }, testInfo) => {
    const dir = shotsDir(testInfo.outputPath("cloud"));
    const kc = await LocalConsole.start({ fakeCloud: true });
    const fake = await FakeModel.start(script);
    try {
      let app = await launch({
        fake,
        prefs: { theme: "dark" },
        files: { "harbour.png": "" },
        // no browser is opened for the sign-in page: Kyro sees a remote shell
        env: { SSH_CONNECTION: "127.0.0.1 1 127.0.0.1 2" },
        settings: settingsFor(fake, kc),
      });
      copyFileSync(join(fixtures, "picture.png"), join(app.home.project, "harbour.png"));
      let page = app.page;
      let sid = (await app.sessions())[0].id;
      // Each step starts with the window in front: a window minimised (by a click elsewhere on this
      // desktop) draws nothing, so the page's waits for a stable element and its screenshots never end.
      const step = (name: string, f: () => Promise<void>) =>
        test.step(name, async () => {
          await app.front();
          await f();
        });

      await step("1: the card's Sign in: the device code, approved by the test member; Show folder before any file", async () => {
        const models = await openSettings(app, "models");
        const card = models.locator("[data-kind=kyro-cloud]");
        await expect(card).toContainText("Sign in to your Kyro console to use Kyro Cloud.", { timeout: 30_000 });
        await card.getByRole("button", { name: "Sign in" }).click();
        const dlg = page.getByRole("dialog", { name: "Sign in to your Kyro console" });
        await expect(dlg.locator(".code")).toHaveText(/^[A-Z0-9]{4}-[A-Z0-9]{4}$/, { timeout: 20_000 });
        const code = (await dlg.locator(".code").textContent())!.trim();
        await kc.approveCode("tester", code);
        await expect(dlg).toHaveCount(0, { timeout: 30_000 });
        await expect(models.locator(".item").filter({ hasText: "kyro-local" }).first()).toContainText("Signed in as Tess Tester", { timeout: 30_000 });
        // the Kyro Cloud card says it is on
        await expect(card).toContainText(/Sparky: chat/, { timeout: 30_000 });
        await expect(card).toContainText("Pictures and songs are saved in");
        await card.scrollIntoViewIfNeeded();
        await shot(page, dir, "kd-cloud-settings-on");
        // Show folder before anything was made: Kyro makes the folder, the file manager is asked to show it (caught
        // here: no Explorer window opens), and no error shows
        const folder = String((await cloudState(app, sid))?.folder ?? "");
        expect(folder).not.toBe("");
        expect(existsSync(folder), "no file was made yet").toBe(false);
        await catchCalls(app, { OpenPath: null });
        await card.getByRole("button", { name: "Show folder" }).click();
        await expect.poll(async () => (await caught(app, "OpenPath")).length).toBe(1);
        expect((await caught(app, "OpenPath"))[0].args[0]).toMatchObject({ path: folder, how: "reveal" });
        expect(existsSync(folder)).toBe(true);
        await expect(card.locator(".saved.error")).toHaveCount(0);
        await page.keyboard.press("Escape");
      });

      await step("2: the flyout lists Sparky under Kyro Cloud; picked, it asks nothing", async () => {
        await until("Kyro Cloud in the model list", async () => ((await cloudState(app, sid))?.state === "on" ? true : undefined), 30_000, 200);
        const fly = await flyout(page);
        await expect(fly.locator(".head", { hasText: /^Kyro Cloud$/ })).toBeVisible({ timeout: 30_000 });
        const sparky = fly.getByRole("button", { name: /Sparky/ });
        await expect(sparky).toBeVisible();
        await shot(page, dir, "kd-cloud-flyout");
        await sparky.click();
        await expect.poll(async () => String(await control(app, sid, "model"))).toBe("Kyro Cloud/Sparky");
        await closeFlyout(page);
      });

      let picSHA = "";
      await step("3-4: Sparky makes a picture: shown in its row, in the Pictures tab, in the viewer", async () => {
        await kc.fakeReset();
        await app.sendMessage("Draw a lighthouse [call:make_picture]");
        const row = await doneRow(page, /^Picture$/);
        picSHA = await checkPicture(row, 256);
        expect((await kc.fakeRequests()).some((r) => r.path.startsWith("/v1/images/generations"))).toBe(true);
        await idle(app, sid);
        await row.scrollIntoViewIfNeeded();
        await shot(page, dir, "kd-cloud-picture");
        await page.getByRole("tab", { name: /Pictures/ }).click();
        await expect(page.locator("#kdp-tabpanel article.card")).toHaveCount(1);
        await row.locator(".pics .pic").click();
        const lb = page.getByRole("dialog", { name: "Picture viewer" });
        await expect(lb).toBeVisible();
        expect((await pictureSize(lb.locator(".stage img"))).w).toBeGreaterThanOrEqual(256);
        await expect(lb.getByRole("button", { name: "Save a copy…" })).toBeVisible();
        await page.keyboard.press("Escape");
        await expect(lb).toBeHidden();
      });

      await step("4b: a picture attached and changed: make_picture with it, the new picture shows", async () => {
        await kc.fakeReset();
        const pic = join(app.home.project, "harbour.png");
        await catchCalls(app, { PickFiles: [pic] });
        await app.composer().click();
        await page.keyboard.press("Control+u");
        const attach = page.getByRole("dialog", { name: "Attach" });
        await expect(attach).toBeVisible();
        await attach.getByRole("button", { name: /Picture…/ }).click({ timeout: 15_000 });
        await expect(page.getByRole("list", { name: "Attached" }).locator("img")).toBeVisible();
        await app.sendMessage("Make the sky purple, keep the lighthouse [call:make_picture images=harbour.png]");
        const row = await doneRow(page, /^Picture$/, 2);
        const sha = await checkPicture(row, 256);
        expect(sha).not.toBe(picSHA);
        const edits = (await kc.fakeRequests()).filter((r) => r.path.startsWith("/v1/images/edits"));
        expect(edits.length).toBe(1);
        expect(edits[0].parts).toContain("image");
        expect(edits[0].parts).toContain("prompt");
        await idle(app, sid);
        await row.scrollIntoViewIfNeeded();
        await shot(page, dir, "kd-cloud-edit");
      });

      await step("4c: an animation: its still with the moving badge, the GIF in the viewer", async () => {
        await app.sendMessage("Animate it [call:retouch_picture image=harbour.png action=animate motion=wink]");
        const row = await doneRow(page, /^Retouch$/);
        await expect(row.locator(".badge")).toHaveText("▶ moving");
        const still = await pictureSize(row.locator(".pics img"));
        expect(still.w).toBeGreaterThan(1);
        await idle(app, sid);
        await row.scrollIntoViewIfNeeded();
        await shot(page, dir, "kd-cloud-animate");
        await row.locator(".pics .pic").click();
        const lb = page.getByRole("dialog", { name: "Picture viewer" });
        const g = await pictureSize(lb.locator(".stage img"));
        expect(g.src).toMatch(/\?type=image\/gif$/);
        await shot(page, dir, "kd-cloud-animate-viewer");
        await page.keyboard.press("Escape");
        await expect(lb).toBeHidden();
      });

      let song = { sha: "", path: "" };
      await step("5-5b: a song: the player loads, plays muted, seeks; the lyrics unfold", async () => {
        await app.sendMessage("A song [call:make_song wav 10s]");
        const row = await doneRow(page, /^Song$/);
        const card = row.locator("[data-kind=song]");
        await expect(card).toContainText("Personal use only · made with Kyro Cloud");
        const audio = card.locator("audio[data-kind=song-audio]");
        await checkSong(audio, 1.5, 3);
        await checkSeek(audio);
        await checkLyrics(card, /La la la/);
        // a picture opened while the song plays opens over the conversation: the song plays on, and Esc leaves the
        // conversation where it was
        await audio.evaluate(async (a: HTMLAudioElement) => {
          a.muted = true;
          a.loop = true;
          a.dataset.kdMark = "1";
          await a.play();
        });
        const anim = doneRows(page, /^Retouch$/).first();
        await anim.scrollIntoViewIfNeeded();
        const log = page.locator("[role=log][aria-label=Conversation]");
        const top = await log.evaluate((el: HTMLElement) => el.scrollTop);
        await anim.locator(".pics .pic").click();
        const lb = page.getByRole("dialog", { name: "Picture viewer" });
        await expect(lb).toBeVisible();
        expect(await audio.evaluate((a: HTMLAudioElement) => a.dataset.kdMark === "1" && !a.paused), "the song plays on").toBe(true);
        await page.keyboard.press("Escape");
        await expect(lb).toBeHidden();
        expect(Math.abs((await log.evaluate((el: HTMLElement) => el.scrollTop)) - top)).toBeLessThanOrEqual(2);
        await audio.evaluate((a: HTMLAudioElement) => {
          a.pause();
          a.loop = false;
        });
        const it = (await app.transcript(sid)).items.filter((x) => x.kind === "tool_call" && x.fields.name === "make_song").at(-1)!;
        song = { sha: it.fields.audio[0].clip.blob, path: it.fields.audio[0].path };
        await idle(app, sid);
        await card.scrollIntoViewIfNeeded();
        await shot(page, dir, "kd-cloud-song");
        await app.call("SetPrefs", { theme: "light" });
        await page.waitForTimeout(400);
        await shot(page, dir, "kd-cloud-song-light");
        await doneRows(page, /^Picture$/).first().scrollIntoViewIfNeeded();
        await shot(page, dir, "kd-cloud-picture-light");
        await app.call("SetPrefs", { theme: "dark" });
      });

      await step("10: remote control on, then a song: the console holds the pictures, never a song", async () => {
        const remote = await openSettings(app, "remote", "Remote control");
        await remote.getByRole("switch", { name: "Remote control for this session" }).click();
        const share = page.getByRole("dialog", { name: "Share this session to your phone" });
        await expect(share.locator(".url .mono")).toHaveText(/\/remote\//, { timeout: 30_000 });
        await share.getByRole("button", { name: "Done" }).click();
        await page.keyboard.press("Escape");
        await app.sendMessage("Another song [call:make_song mp3 10s]");
        await doneRow(page, /^Song$/, 2);
        await idle(app, sid);
        const items = (await app.transcript(sid)).items.filter((x) => x.kind === "tool_call");
        const songs = items.flatMap((x) => (x.fields.audio ?? []).map((a: any) => a.clip.blob));
        const moving = items.flatMap((x) => (x.fields.moving ?? []).filter(Boolean).map((m: any) => m.blob));
        const pics = items.flatMap((x) => (x.fields.images ?? []).map((m: any) => m.blob));
        expect(songs.length).toBe(2);
        const blobs = await until("the pictures on the console", async () => {
          const b = await kc.remoteBlobs();
          return pics.every((p) => b.some((x) => x.blob === p)) ? b : undefined;
        }, 30_000, 300);
        expect(blobs.some((b) => songs.includes(b.blob) || moving.includes(b.blob) || /^audio\//.test(b.content_type))).toBe(false);
        const off = await openSettings(app, "remote", "Remote control");
        await off.getByRole("switch", { name: "Remote control for this session" }).click();
        await page.keyboard.press("Escape");
      });

      const conv = String((await app.transcript(sid)).state.desktop?.conversation ?? "");
      expect(conv).toMatch(/\.jsonl$/);

      await step("6: the window reloaded: the picture and the song again", async () => {
        await page.reload();
        await expect(page.locator("[data-kind=tool_call]").first()).toBeVisible({ timeout: 30_000 });
        await checkPicture(await doneRow(page, /^Picture$/), 256);
        await checkSong((await doneRow(page, /^Song$/)).locator("audio[data-kind=song-audio]"), 1.5, 3);
      });

      /** Quits, starts the app again in the same home, reopens the conversation; the history item. */
      const reopen = async () => {
        await app.quit({ keep: true });
        // the window's start reopens the project's newest conversation (On start: reopen); asked for by its path, it is that session
        app = await launch({ fake, home: app.home, folder: false, env: { SSH_CONNECTION: "127.0.0.1 1 127.0.0.1 2" } });
        page = app.page;
        const same = (a: string) => a.replace(/\//g, "\\").toLowerCase() === conv.replace(/\//g, "\\").toLowerCase();
        let s = await until("the window's start", async () => (await app.sessions()).find((x) => x.state === "ready"), 30_000, 200).catch(() => undefined);
        if (!s || !same(s.conversation)) {
          const opened = await app.call("OpenSession", { folder: app.home.project, conversation: conv });
          s = await until("the reopened session", async () => (await app.sessions()).find((x) => x.id === opened.id && x.state === "ready"), 60_000, 200);
        }
        sid = s!.id;
        expect(same(s!.conversation), `${s!.conversation} is ${conv}`).toBe(true);
        const hist = page.locator("[data-kind=history]").last();
        // The window's start reopens the newest conversation once it has read the project's list; before that it
        // opens a new one: then the conversation is chosen in the sessions rail, as a user would.
        if (!(await hist.waitFor({ state: "visible", timeout: 8_000 }).then(() => true, () => false))) {
          await page.getByRole("navigation", { name: "Projects and sessions" }).getByRole("button", { name: /^Draw a lighthouse \[call:make_picture\]/ }).first().click();
        }
        await expect(hist).toBeVisible({ timeout: 30_000 });
        return hist;
      };

      await step("7: quit, started again, the conversation reopened: the history shows them, the Pictures tab again", async () => {
        const hist = await reopen();
        expect((await pictureSize(hist.locator(".hpic img").first())).w).toBeGreaterThanOrEqual(256);
        await expect(hist.locator(".hpic .badge")).toHaveCount(1);
        await checkSong(hist.locator("audio[data-kind=song-audio]").first(), 1.5, 3);
        await hist.scrollIntoViewIfNeeded();
        await shot(page, dir, "kd-cloud-reopened");
        // a history thumbnail opens the viewer over the conversation: the animation's GIF plays there, with when it
        // was made and its turn; Esc leaves the history where it was read
        const log = page.locator("[role=log][aria-label=Conversation]");
        const moving = hist.locator(".hpic", { has: page.locator(".badge") }).first();
        await moving.scrollIntoViewIfNeeded();
        const top = await log.evaluate((el: HTMLElement) => el.scrollTop);
        await moving.click();
        const lb = page.getByRole("dialog", { name: "Picture viewer" });
        await expect(lb).toBeVisible();
        expect((await pictureSize(lb.locator(".stage img"))).src).toMatch(/\?type=image\/gif$/);
        await expect(lb).toContainText(/Kyro Cloud · retouch_picture · turn \d+/);
        await expect(lb).not.toContainText("earlier in this conversation");
        await shot(page, dir, "kd-cloud-reopened-viewer");
        await page.keyboard.press("Escape");
        await expect(lb).toBeHidden();
        expect(Math.abs((await log.evaluate((el: HTMLElement) => el.scrollTop)) - top)).toBeLessThanOrEqual(2);
        // the Pictures tab lists the three made pictures again, as made, with their turn
        await expect.poll(async () => ((await app.transcript(sid)).state.desktop?.pictures ?? []).filter((p: any) => p.kind === "made").length).toBe(3);
        await page.getByRole("tab", { name: /Pictures/ }).click();
        const cards = page.locator("#kdp-tabpanel article.card");
        await expect(cards).toHaveCount(3);
        await expect(cards.filter({ hasText: /turn \d+ · Kyro Cloud/ })).toHaveCount(3);
      });

      await step("7b: the blob cache gone: both play again; the song file changed: no longer at it", async () => {
        await app.quit({ keep: true });
        const blobs = join(app.home.dir, "cache", "blobs");
        for (const f of readdirSync(blobs)) rmSync(join(blobs, f), { force: true });
        let hist = await reopen();
        expect((await pictureSize(hist.locator(".hpic img").first())).w).toBeGreaterThanOrEqual(256);
        await checkSong(hist.locator("audio[data-kind=song-audio]").first(), 1.5, 3);
        await app.quit({ keep: true });
        appendFileSync(song.path, Buffer.from([0]));
        hist = await reopen();
        await expect(hist).toContainText("The song file is no longer at " + song.path);
        await shot(page, dir, "kd-cloud-song-changed");
      });

      await step("9: the member switched off: the local model's make_picture says why, the picker and the card follow", async () => {
        await kc.setCloud("tester", false);
        await kc.fakeReset();
        await app.command(sid, { type: "set_control", name: "model", value: "fake/fake-model" });
        await expect.poll(async () => String(await control(app, sid, "model"))).toBe("fake/fake-model");
        await app.sendMessage("draw with the local model please");
        const err = page.locator("[data-kind=tool_call][data-status=error]").filter({ has: page.locator(".label", { hasText: /^Picture$/ }) }).last();
        await expect(err).toBeVisible({ timeout: 60_000 });
        await expect(err).toContainText(OFF);
        await idle(app, sid);
        // nothing reached the service (its model list, which the console reads in the background, aside)
        expect((await kc.fakeRequests()).filter((r) => !r.path.startsWith("/v1/models"))).toEqual([]);
        await until("the picker without Kyro Cloud", async () => ((await cloudState(app, sid))?.state === "off" ? true : undefined), 30_000, 200);
        const fly = await flyout(page);
        await expect(fly.locator(".head", { hasText: /^Kyro Cloud$/ })).toHaveCount(0, { timeout: 30_000 });
        await closeFlyout(page);
        await err.scrollIntoViewIfNeeded();
        await page.waitForTimeout(800); // the popover's close settles
        await shot(page, dir, "kd-cloud-off-row");
        const models = await openSettings(app, "models");
        const card = models.locator("[data-kind=kyro-cloud]");
        await expect(card).toContainText(OFF);
        await serversShown(models);
        await card.scrollIntoViewIfNeeded();
        await shot(page, dir, "kd-cloud-settings-off");
        await page.keyboard.press("Escape");
        await kc.setCloud("tester", true);
      });

      await step("phone-narrow: no sideways scroll", async () => {
        // the window's page made phone-narrow (CDP's device metrics; the window itself stays)
        const cdp = await page.context().newCDPSession(page);
        await cdp.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 1, mobile: false });
        try {
          await page.waitForTimeout(800);
          await page.locator("[data-kind=song]").first().scrollIntoViewIfNeeded().catch(() => undefined);
          await noSideScroll(page);
          await shot(page, dir, "kd-cloud-phone");
        } finally {
          await cdp.send("Emulation.clearDeviceMetricsOverride");
        }
      });

      await step("8: signed out (another home): no Kyro Cloud group, the card says to sign in, no make_picture offered", async () => {
        const out = await launch({ fake, prefs: { theme: "light" }, settings: settingsFor(fake, kc) });
        await out.front();
        const osid = (await out.sessions())[0].id;
        await until("Kyro Cloud's state", async () => ((await cloudState(out, osid))?.state === "signed_out" ? true : undefined), 30_000, 200);
        const fly = await flyout(out.page);
        await expect(fly.getByRole("button", { name: /fake-model/ })).toBeVisible();
        await expect(fly.locator(".head", { hasText: /^Kyro Cloud$/ })).toHaveCount(0);
        await closeFlyout(out.page);
        const models = await openSettings(out, "models");
        const card = models.locator("[data-kind=kyro-cloud]");
        await expect(card).toContainText("Sign in to your Kyro console to use Kyro Cloud.");
        await expect(card.getByRole("button", { name: "Sign in" })).toBeVisible();
        await serversShown(models);
        await card.scrollIntoViewIfNeeded();
        await shot(out.page, dir, "kd-cloud-settings-signed-out");
        await out.page.keyboard.press("Escape");
        const before = (await fake.chats()).length;
        await out.sendMessage("hello signed out");
        await out.waitForText("Fake reply to: hello signed out");
        const req = (await fake.chats()).slice(before).at(-1)!;
        expect(req.tools ?? []).not.toContain("make_picture");
        expect(req.tools ?? []).not.toContain("make_song");
      });

      expect(await kc.keyLeaks()).toBe(0);
    } finally {
      await fake.stop().catch(() => undefined);
      await kc.stop();
    }
  });
});
