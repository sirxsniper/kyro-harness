// Remote control watched from the web, end to end with real code and no
// real account: the real window (a throwaway home, the fake model server
// for its model) and a real Kyro console on this computer (lib/console.ts:
// the kyro-console checkout $KD_CONSOLE_DIR, its fake engine, a throwaway
// data folder, free ports, test accounts with two-step on), with the
// installed Edge as the browser that watches. Skipped without
// $KD_CONSOLE_DIR.
//
// The window signs in to the console with the device code, approved in
// Edge by the test account; remote control goes on for the session; a page
// signed in as the same account opens its address: the window says
// "1 watching", the page has the conversation so far and a turn streaming
// live; from the page a message is sent, a permission card answered yes
// and another no with words (the call's row names its file while the card
// waits), a turn stopped (no "Stopping…" left under it); another account
// and a browser not signed in get nothing; the page leaving is
// "0 watching"; End on the page tells the window why remote control went
// off; turned on again, a phone-wide page reads whole, and the window's
// own off ends the pages in the window's words. Screenshots of both sides
// go to $KD_RC_SHOTS (else the test's results).

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { chromium, type Browser, type BrowserContext, type Locator, type Page } from "playwright-core";
import { test, expect, type App } from "../lib/fixtures.ts";
import { FakeModel } from "../lib/fake.ts";
import { until } from "../lib/env.ts";
import { consoleDir, LocalConsole } from "../lib/console.ts";
import { openSettings } from "./settings-lib.ts";

const script = {
  models: [{ id: "fake-model", context: 131072, reasoning: true }],
  tps: 60,
  turns: [
    { name: "write", match: { user: "(?i)write a file" }, reply: [
      { reasoning: "I will write hello.txt." },
      { text: "Writing it now." },
      { tool: "write_file", args: { file_path: "hello.txt", content: "Hello from the fake model.\n" } },
    ] },
    { name: "after-write", match: { tool: "write_file" }, reply: [{ text: "Done: {{tool_result}}" }] },
    { name: "read", match: { user: "(?i)read the file" }, reply: [{ tool: "read_file", args: { file_path: "notes.md" } }] },
    { name: "after-read", match: { tool: "read_file" }, reply: [{ text: "The file is read." }] },
    { name: "slow", match: { user: "(?i)slowly" }, reply: [{ text: "Slow " }, { long: 120, tps: 8 }, { text: " The end." }] },
    { name: "story", match: { user: "(?i)long story" }, reply: [{ text: "Once upon a time " }, { long: 3000, tps: 40 }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

test.describe("remote control watched from a real console", () => {
  test.skip(!consoleDir(), "set KD_CONSOLE_DIR to a kyro-console checkout to run it");
  test.setTimeout(8 * 60_000);

  test("the page watches and drives the window's session; the window counts it and hears its End", async ({ launch }, testInfo) => {
    const shots = process.env.KD_RC_SHOTS || testInfo.outputPath("rc");
    const kc = await LocalConsole.start();
    const fake = await FakeModel.start(script);
    let edge: Browser | undefined;
    try {
      const app = await launch({
        fake,
        files: { "notes.md": "# Notes\n\nA line to read.\n" },
        // no browser is opened for the sign-in page: Kyro sees a remote shell
        env: { SSH_CONNECTION: "127.0.0.1 1 127.0.0.1 2" },
        settings: {
          providers: [
            { name: "fake", kind: "openai", base_url: fake.url, preset: "custom" },
            { name: "kyro-local", kind: "openai", base_url: kc.base.replace("localhost", "127.0.0.1") + "/v1", preset: "kyro" },
          ],
          model: { provider: "fake", model: "fake-model" },
        },
      });
      const page = app.page;
      const shot = async (p: Page, name: string) => p.screenshot({ path: join(shots, name + ".png") });
      edge = await chromium.launch({ channel: "msedge", headless: true });
      const errors: string[] = [];
      const watch = (p: Page, who: string) => p.on("pageerror", (e) => errors.push(`${who}: ${String(e)}`));

      // ---- the window signs in with the device code, approved in Edge as the test account
      const own = await edge.newContext({ viewport: { width: 1440, height: 900 } });
      let url = "";
      await test.step("sign in with the device code", async () => {
        const models = await openSettings(app, "models");
        await models.getByRole("button", { name: "More for kyro-local" }).click();
        await page.getByRole("menuitemradio", { name: /Sign in with your Kyro account/ }).click();
        const dlg = page.getByRole("dialog", { name: "Sign in to your Kyro console" });
        await expect(dlg.locator(".code")).toHaveText(/^[A-Z0-9]{4}-[A-Z0-9]{4}$/, { timeout: 20_000 });
        const code = (await dlg.locator(".code").textContent())!.trim();
        await shot(page, "app-sign-in-code");
        const p = await kc.signIn(own, "tester", "/device?code=" + code);
        watch(p, "device page");
        await kc.approve(p, "tester", code);
        await shot(p, "console-device-approved");
        await expect(dlg).toHaveCount(0, { timeout: 30_000 });
        await expect(models.locator(".item").filter({ hasText: "kyro-local" }).first()).toContainText("Signed in as Tess Tester", { timeout: 30_000 });
        await p.close();
      });

      await test.step("remote control on, and the conversation so far", async () => {
        const remote = await openSettings(app, "remote", "Remote control");
        await remote.getByRole("switch", { name: "Remote control for this session" }).click();
        const share = page.getByRole("dialog", { name: "Share this session to your phone" });
        url = await until("the address shown", async () => (await share.locator(".url .mono").textContent())?.trim(), 30_000);
        expect(url).toMatch(/^http:\/\/localhost:\d+\/remote\/[A-Za-z0-9_-]{32}$/);
        await expect(share.getByRole("status")).toContainText("No page is open yet.");
        await share.getByRole("button", { name: "Done" }).click();
        await page.keyboard.press("Escape");
        await app.sendMessage("hello there");
        await app.waitForText("Fake reply to: hello there");
        await app.sendMessage("read the file");
        await app.waitForText("The file is read.");
      });
      const rid = url.split("/").pop()!;
      const watching = async () => (await page.locator("body").innerText()).match(/\d+ watching/g) ?? [];

      // ---- the page, signed in as the same account
      let v = await own.newPage(); // signed in as the test account already
      watch(v, "page");
      await test.step("the page opens: 1 watching, the history", async () => {
        await v.goto(url);
        await expect(v).toHaveURL(new RegExp("/chat/code/" + rid + "$"));
        await expect(v.locator(".cm-rc")).toContainText("Fake reply to: hello there", { timeout: 20_000 });
        await expect(v.locator(".cm-rc")).toContainText("Read notes.md");
        await until("1 watching", async () => (await watching()).every((w) => w === "1 watching") && (await watching()).length > 0, 15_000);
        await shot(v, "page-history");
        await shot(page, "app-1-watching");
      });

      await test.step("a turn streams live on the page", async () => {
        await app.sendMessage("tell it slowly please");
        await expect(v.locator(".cm-rc")).toContainText("Slow the quick brown fox", { timeout: 20_000 });
        expect(await app.screenText()).not.toContain("The end.");
        await shot(v, "page-streaming");
        await expect(v.locator(".cm-rc")).toContainText("The end.", { timeout: 60_000 });
      });

      const box = () => v.locator(".cm-rc textarea").first();
      // The page's controls are pressed where they are on screen, as a hand does: Playwright's own click scrolls
      // the session's column sideways first (the Work sidebar waits, hidden, past its right edge), which no
      // mouse or key does; the column is checked never to have moved.
      const press = async (l: Locator) => {
        await expect(l).toBeVisible();
        const b = (await l.boundingBox())!;
        await v.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
      };
      const sideways = () => v.evaluate(() => (document.querySelector(".cm-rc") as HTMLElement | null)?.scrollLeft ?? 0);
      await test.step("a message from the page, a card answered yes there", async () => {
        await press(box());
        await v.keyboard.type("write a file please");
        await v.keyboard.press("Enter");
        const card = v.locator(".ask").first();
        await expect(card).toContainText("hello.txt", { timeout: 30_000 });
        // the call's row names its file while the card waits (it said "Writing Write")
        await expect(v.locator(".cm-rc [data-tg]").filter({ hasText: /^Writing hello\.txt/ })).toHaveCount(1);
        expect(await v.locator(".cm-rc").innerText()).not.toContain("Writing Write");
        await shot(v, "page-card");
        await press(card.getByRole("button", { name: "Yes, change it" }));
        await app.waitForText("Done: Created hello.txt", 30_000);
        expect(readFileSync(join(app.home.project, "hello.txt"), "utf8")).toBe("Hello from the fake model.\n");
        expect((await fake.chats()).some((c: any) => c.user === "write a file please")).toBe(true);
        await shot(page, "app-answered-from-page");
      });

      await test.step("a card answered no with words from the page", async () => {
        await press(box());
        await v.keyboard.type("write a file again");
        await v.keyboard.press("Enter");
        const card = v.locator(".ask").first();
        await expect(card).toBeVisible({ timeout: 30_000 });
        await press(card.getByRole("button", { name: /^No, and tell Kyro/ }));
        await expect(card.locator("input[type=text], textarea").first()).toBeFocused();
        await v.keyboard.type("Put it in notes.md instead");
        await press(card.getByRole("button", { name: "No", exact: true }));
        await app.waitForText("Put it in notes.md instead", 30_000);
        await until("the model told", async () => JSON.stringify(await fake.chats()).includes("They said: Put it in notes.md instead"), 20_000);
      });

      await test.step("Stop on the page: the turn stops, no Stopping… stays", async () => {
        await app.sendMessage("tell me a long story");
        await expect(v.locator(".cm-rc")).toContainText("Once upon a time", { timeout: 20_000 });
        await press(v.locator(".cm-rc button[aria-label='Stop']").first());
        await app.waitForText("Stopped", 20_000);
        await expect(v.locator(".cm-rc")).toContainText("Stopped", { timeout: 20_000 });
        await v.waitForTimeout(2500);
        expect(await v.locator(".cm-rc").innerText()).not.toContain("Stopping…");
        expect(await sideways(), "the session's column never moves sideways").toBe(0);
        await shot(v, "page-stopped");
      });

      await test.step("another account and a browser not signed in get nothing", async () => {
        const other = await edge!.newContext({ viewport: { width: 1280, height: 860 } });
        const o = await kc.signIn(other, "other", "/chat");
        await o.goto(url);
        await expect(o.locator("body")).toContainText("is not here any more", { timeout: 20_000 });
        const api = await o.evaluate(async (rid) => {
          const csrf = (await (await fetch("/console/api/auth/state")).json()).csrf;
          const send = await fetch(`/console/api/remote/${rid}/send`, { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf }, body: JSON.stringify({ id: crypto.randomUUID(), text: "intruder" }) });
          const list = await (await fetch("/console/api/remote")).json();
          return [(await fetch(`/console/api/remote/${rid}`)).status, (await fetch(`/console/api/remote/${rid}/stream`)).status, send.status, list.remotes.length];
        }, rid);
        expect(api).toEqual([404, 404, 404, 0]);
        await shot(o, "other-account");
        await other.close();
        const none = await edge!.newContext();
        const u = await none.newPage();
        await u.goto(url);
        await expect(u).toHaveURL(/\/signin\?next=/);
        expect(await u.evaluate(async (rid) => (await fetch(`/console/api/remote/${rid}`)).status, rid)).toBe(401);
        await none.close();
        expect((await fake.chats()).some((c: any) => c.user === "intruder")).toBe(false);
        expect(await watching()).toContain("1 watching");
      });

      await test.step("the page leaves: 0 watching", async () => {
        await v.close();
        await until("0 watching", async () => (await watching()).length > 0 && (await watching()).every((w) => w === "0 watching"), 15_000);
        await shot(page, "app-0-watching");
      });

      await test.step("End on the page: the window says why remote control is off", async () => {
        v = await own.newPage();
        watch(v, "page");
        await v.goto(url);
        await until("1 watching", async () => (await watching()).includes("1 watching"), 15_000);
        await press(v.locator(".cm-rc").getByRole("button", { name: /More/ }).first());
        await press(v.getByText("End remote control", { exact: true }));
        await press(v.locator("dialog[open]").getByRole("button", { name: "End" }));
        await expect(v.locator(".cm-rc")).toContainText("Ended on the console.", { timeout: 20_000 });
        await app.waitForText("Remote control was ended on the console.", 20_000);
        await until("the chips gone", async () => (await watching()).length === 0, 15_000);
        const remote = await openSettings(app, "remote", "Remote control");
        await expect(remote).toContainText("Off · Remote control was ended on the console.");
        await shot(page, "app-ended-from-page");
        await page.keyboard.press("Escape");
      });

      let phone: BrowserContext | undefined;
      await test.step("on again: the same address, a phone-wide page reads whole", async () => {
        const remote = await openSettings(app, "remote", "Remote control");
        await remote.getByRole("switch", { name: "Remote control for this session" }).click();
        const share = page.getByRole("dialog", { name: "Share this session to your phone" });
        expect(await until("the address shown", async () => (await share.locator(".url .mono").textContent())?.trim(), 30_000)).toBe(url);
        await share.getByRole("button", { name: "Done" }).click();
        await page.keyboard.press("Escape");
        phone = await edge!.newContext({ viewport: { width: 375, height: 812 }, isMobile: true, hasTouch: true, deviceScaleFactor: 2 });
        await phone.addCookies(await own.cookies());
        const ph = await phone.newPage();
        watch(ph, "phone");
        await ph.goto(url);
        await expect(ph.locator(".cm-rc")).toContainText("Online", { timeout: 20_000 });
        await until("2 watching", async () => (await watching()).includes("2 watching"), 20_000);
        const w = await ph.evaluate(() => [document.documentElement.scrollWidth, document.documentElement.clientWidth]);
        expect(w[0], "no sideways scroll at 375 px").toBeLessThanOrEqual(w[1]);
        await shot(ph, "phone-page");
      });

      await test.step("off in the window: the pages end, in the window's words", async () => {
        const remote = await openSettings(app, "remote", "Remote control");
        await remote.getByRole("switch", { name: "Remote control for this session" }).click();
        await expect(remote.getByRole("switch", { name: "Remote control for this session" })).toHaveAttribute("aria-checked", "false", { timeout: 20_000 });
        // a console that names the app sharing the session (kyro-console kd012 on) says the window's words
        const names = await v.evaluate(async (rid) => "app" in (await (await fetch(`/console/api/remote/${rid}`)).json()).remote, rid);
        await expect(v.locator(".cm-rc")).toContainText(names ? "Remote control ended in Kyro Desktop." : "Remote control ended", { timeout: 20_000 });
        await expect(v.locator(".cm-rc textarea").first()).toHaveAttribute("placeholder", "Remote control has ended");
        await shot(v, "page-ended-in-window");
        await page.keyboard.press("Escape");
      });

      expect(errors).toEqual([]);
      await phone?.close();
      await own.close();
    } finally {
      await edge?.close().catch(() => undefined);
      await fake.stop();
      await kc.stop();
    }
  });
});
