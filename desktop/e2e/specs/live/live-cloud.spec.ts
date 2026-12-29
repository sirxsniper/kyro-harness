// Kyro Cloud live (SPEC 7.3, "Real window, real Sparky"): the real window
// against production, kyro.skynest.uk, with a throwaway Kyro Desktop home
// signed in with a device code the owner approves once (the code is printed
// and the spec waits up to 10 minutes for it), the real Sparky, Sparky-Image
// and sparky-music-flash. The same checks as the fake run (cloud-lib.ts),
// with real sizes: a picture at least 512 px wide, a 20 s song (15-25 s)
// that plays and seeks. The device is signed out at the end (Settings ›
// Models › Sign out) whatever failed before (a finally around every step:
// the device the owner approved never stays signed in on the console), and
// the home goes with the run. A sign-out that fails says to remove the
// device on the console's devices page.
//
// Never part of a default run: skipped unless KD_LIVE_CONSOLE is set
// (https://kyro.skynest.uk), run in the live project:
//
//   KD_LIVE_CONSOLE=https://kyro.skynest.uk npx playwright test --project=live specs/live/live-cloud.spec.ts
//
// It takes the shared picture and song queue for a few minutes (announce it
// first). Screenshots go to $KD_CLOUD_SHOTS (else the test's results); no
// key, token or code is written anywhere but the throwaway home.

import type { Page } from "@playwright/test";
import type { App } from "../../lib/app.ts";
import { test, expect } from "../../lib/fixtures.ts";
import { until } from "../../lib/env.ts";
import { openSettings } from "../settings-lib.ts";
import { checkLyrics, checkPicture, checkSeek, checkSong, doneRows, shot, shotsDir } from "../cloud/cloud-lib.ts";

const consoleURL = (process.env.KD_LIVE_CONSOLE ?? "").replace(/\/+$/, "");
const STEP = 6 * 60_000;

test.skip(!consoleURL, "the live Kyro Cloud run needs KD_LIVE_CONSOLE (https://kyro.skynest.uk) and the owner's approval of one device code");

/** Signs the throwaway home's device out (Settings › Models › the console's ⋯ › Sign out, on the console too): Kyro
 * Cloud says to sign in then. Nothing to do when it never got signed in (Sign out is off). */
async function signOut(app: App): Promise<void> {
  const page = app.page;
  for (let i = 0; i < 3; i++) await page.keyboard.press("Escape").catch(() => undefined); // a dialog, a flyout, a view
  const models = await openSettings(app, "models");
  await models.getByRole("button", { name: "More for kyro" }).click();
  const item = page.getByRole("menuitem", { name: /^Sign out/ });
  if (await item.isDisabled()) {
    await page.keyboard.press("Escape");
    return;
  }
  await item.click();
  await expect(models.locator("[data-kind=kyro-cloud]")).toContainText("Sign in to your Kyro console to use Kyro Cloud.", { timeout: 60_000 });
}

async function done(page: Page, label: RegExp) {
  const rows = doneRows(page, label);
  await expect.poll(() => rows.count(), { timeout: STEP }).toBeGreaterThanOrEqual(1);
  return rows.last();
}

test("Kyro Cloud live: a real picture and a real song in the window, then signed out", async ({ launch }, testInfo) => {
  test.setTimeout(30 * 60_000);
  const dir = shotsDir(testInfo.outputPath("cloud-live"));
  const app = await launch({
    noServer: true,
    prefs: { theme: "dark" },
    env: { SSH_CONNECTION: "127.0.0.1 1 127.0.0.1 2" }, // no browser opens: the owner approves on his own device
    settings: {
      mode: "auto",
      providers: [{ name: "kyro", kind: "openai", base_url: consoleURL + "/v1", preset: "kyro" }],
      model: { provider: "", model: "" },
      reserved_ports: ["8080", "8090-8092", "8888", "18080"],
    },
  });
  const page = app.page;
  const sid = (await app.sessions())[0].id;

  try {
    await test.step("sign in: one device code for the owner to approve", async () => {
      const models = await openSettings(app, "models");
      await models.getByRole("button", { name: "More for kyro" }).click();
      await page.getByRole("menuitemradio", { name: /Sign in with your Kyro account/ }).click();
      const dlg = page.getByRole("dialog", { name: "Sign in to your Kyro console" });
      await expect(dlg.locator(".code")).toHaveText(/^[A-Z0-9]{4}-[A-Z0-9]{4}$/, { timeout: 30_000 });
      const code = (await dlg.locator(".code").textContent())!.trim();
      console.log(`Kyro Cloud live: approve the code ${code} at ${consoleURL}/device (waiting up to 10 minutes)`);
      await expect(dlg).toHaveCount(0, { timeout: 10 * 60_000 });
      const card = models.locator("[data-kind=kyro-cloud]");
      await expect(card).toContainText(/Sparky/, { timeout: 60_000 });
      await shot(page, dir, "live-cloud-settings-on");
      await page.keyboard.press("Escape");
    });

    await test.step("Sparky, picked from the Kyro Cloud group", async () => {
      await until("Kyro Cloud on", async () => ((await app.transcript(sid)).state.desktop?.cloud?.state === "on" ? true : undefined), 60_000, 500);
      await app.command(sid, { type: "set_control", name: "model", value: "Kyro Cloud/Sparky" });
      await until("Sparky chosen", async () => ((await app.transcript(sid)).state.controls?.find((c: any) => c.name === "model")?.value === "Kyro Cloud/Sparky" ? true : undefined), 60_000, 500);
    });

    await test.step("a real picture", async () => {
      await app.sendMessage("Make a picture of a lighthouse at dusk.");
      const row = await done(page, /^Picture$/);
      await checkPicture(row, 512);
      await row.scrollIntoViewIfNeeded();
      await shot(page, dir, "live-cloud-picture");
    });

    await test.step("a real song: plays and seeks", async () => {
      await app.sendMessage("Make a 20 second instrumental song called Harbour Lights.");
      const row = await done(page, /^Song$/);
      const card = row.locator("[data-kind=song]");
      const audio = card.locator("audio[data-kind=song-audio]");
      await checkSong(audio, 15, 25);
      await checkSeek(audio);
      await checkLyrics(card, /\S/).catch(() => undefined); // an instrumental may have none
      await card.scrollIntoViewIfNeeded();
      await shot(page, dir, "live-cloud-song");
    });
  } finally {
    // whatever failed above: the device is signed out on the console too
    await test.step("signed out at the end", () => signOut(app)).catch((e) => {
      console.log(`Kyro Cloud live: the device could not be signed out (${e instanceof Error ? e.message.split("\n")[0] : e}): remove it on ${consoleURL}'s devices page`);
      throw e;
    });
  }
});
