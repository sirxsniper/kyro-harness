// Settings › Models' Kyro console sign-in and Remote control, in the real
// window against a fake Kyro console: a server set up with a key signs in
// with the account (the device code in the Settings dialog, confirmed on
// the console), remote control turns on (the console's socket: hello,
// ready with the session's address), the address shows as a QR code and
// can be copied, and turns off again; Sign out forgets the sign-in. The
// dialog and the servers' card say where the sign-in and the keys are kept,
// and the signed-in row reads whole at the window's smallest and at its
// usual size.

import { existsSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Locator } from "@playwright/test";
import { test, expect } from "../lib/fixtures.ts";
import { FakeModel } from "../lib/fake.ts";
import { until } from "../lib/env.ts";
import { FakeConsole, keysFile, openSettings, row, shot, stub, stubCalls } from "./settings-lib.ts";

test("the console's sign-in from Settings, remote control with its QR code, sign out", async ({ launch }) => {
  const upstream = await FakeModel.start({ models: [{ id: "velo", context: 131072, reasoning: true }], default: { reply: [{ text: "Velo reply to: {{user}}" }] } });
  const kyro = await FakeConsole.start(upstream.url, [{ id: "velo", filters: true, ultracode: false }]);
  try {
    const app = await launch({
      noServer: true,
      env: { SSH_CONNECTION: "127.0.0.1 1 127.0.0.1 2" },
      settings: { providers: [{ name: "kyro", kind: "openai", base_url: kyro.base, preset: "kyro", key_name: "kyro" }], model: { provider: "kyro", model: "velo" } },
    });
    writeFileSync(keysFile(app), JSON.stringify({ kyro: "kyro-e2e-key" }));
    const page = app.page;
    const id = (await app.sessions())[0].id;

    // Remote control with only a key: the engine says the account sign-in is needed.
    let remote = await openSettings(app, "remote", "Remote control");
    await remote.getByRole("switch", { name: "Remote control for this session" }).click();
    await expect(row(remote, "Share this session to your phone").getByRole("status")).toContainText(/sign-in|sign in/i, { timeout: 20_000 });
    await shot(app, "remote-needs-sign-in");
    // No code to show: the share dialog stays shut.
    await expect(page.getByRole("dialog", { name: "Share this session to your phone" })).toHaveCount(0);
    await expect(remote.getByRole("switch", { name: "Remote control for this session" })).toHaveAttribute("aria-checked", "false");
    expect(kyro.hellos).toHaveLength(0);

    // Sign in with the account, from the server's menu: the code in the Settings dialog.
    const models = await openSettings(app, "models");
    const server = models.locator(".item").filter({ hasText: "kyro" }).first();
    await expect(server).toContainText(new URL(kyro.url).host, { timeout: 20_000 });
    await models.getByRole("button", { name: "More for kyro" }).click();
    await page.getByRole("menuitemradio", { name: /Sign in with your Kyro account/ }).click();
    const dlg = page.getByRole("dialog", { name: "Sign in to your Kyro console" });
    await expect(dlg).toBeVisible({ timeout: 20_000 });
    await expect(dlg.locator(".code")).toHaveText("KDTS-7Q4X");
    await expect(dlg).toContainText(kyro.url + "/device");
    // Where the sign-in will be kept: a file in this home's signin folder, not Credential Manager (a throwaway home is as open as its folder).
    await expect(dlg).toContainText(`Your sign-in is kept in a file in ${join(app.home.dir, "signin")}. Anyone who can open that folder can read it.`);
    await expect(dlg).not.toContainText("Credential Manager");
    await stub(app, { ClipboardWrite: null });
    await dlg.getByRole("button", { name: "Copy the address" }).click();
    expect((await stubCalls(app, "ClipboardWrite")).at(-1)?.args[0]).toMatch(new RegExp("^" + kyro.url + "/device"));
    await shot(app, "remote-sign-in-dialog");
    kyro.approve();
    await expect(dlg).toHaveCount(0, { timeout: 30_000 });
    await expect(server).toContainText(/signed in/i, { timeout: 30_000 });
    const signins = join(app.home.dir, "signin");
    await until("the sign-in kept", () => existsSync(signins) && readdirSync(signins).some((f) => f.endsWith(".json")));
    await shot(app, "remote-signed-in");

    // The card says where the keys and the sign-ins really are: this home's keys.json and its signin folder.
    await expect(models).toContainText(`Keys are kept in ${keysFile(app)}, and Kyro account sign-ins in ${signins}: anyone who can open that folder can read them. Never in a settings file.`);
    // The account reads whole: who, then when the sign-in ends, each on its line; Test and the menu beside the server's name.
    await expect(server.locator(".acct")).toContainText(/Signed in as Test User \(member\)/);
    await rowReads(server, "usual");
    await shot(app, "models-signed-in-row");
    // The window at its smallest (880 × 560): the account goes under the name, still whole.
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Emulation.setDeviceMetricsOverride", { width: 880, height: 560, deviceScaleFactor: 0, mobile: false });
    try {
      await server.scrollIntoViewIfNeeded();
      await rowReads(server, "smallest");
      await shot(app, "models-signed-in-row-880");
    } finally {
      await cdp.send("Emulation.clearDeviceMetricsOverride");
      await cdp.detach();
    }

    // Remote control on: the console's socket gets the session's hello; the dialog shows the address as a QR code.
    remote = await openSettings(app, "remote");
    await remote.getByRole("switch", { name: "Remote control for this session" }).click();
    const share = page.getByRole("dialog", { name: "Share this session to your phone" });
    await expect(share).toBeVisible({ timeout: 20_000 });
    await expect(share.getByRole("img", { name: "QR code of the address" })).toBeVisible({ timeout: 30_000 });
    await until("the console's hello", () => kyro.hellos[0]);
    expect(kyro.hellos[0].type).toBe("hello");
    expect(String(kyro.hellos[0].folder ?? "").toLowerCase()).toContain("project");
    const url = await until("the address shown", async () => (await share.locator(".url .mono").textContent())?.trim());
    expect(url).toMatch(new RegExp("^" + kyro.url + "/s/"));
    await expect(share.getByRole("status")).toContainText("No page is open yet.");
    await share.getByRole("button", { name: "Copy" }).click();
    expect((await stubCalls(app, "ClipboardWrite")).at(-1)?.args[0]).toBe(url);
    await shot(app, "remote-qr");
    await share.getByRole("button", { name: "Done" }).click();
    await expect(remote).toContainText("On · no page is open yet");
    await expect(remote.getByRole("switch", { name: "Remote control for this session" })).toHaveAttribute("aria-checked", "true");
    expect((await app.transcript(id)).state.desktop?.remote?.state).toBe("connected");
    await shot(app, "remote-on");

    // Off: the socket closes.
    await remote.getByRole("switch", { name: "Remote control for this session" }).click();
    await expect(remote.getByRole("switch", { name: "Remote control for this session" })).toHaveAttribute("aria-checked", "false", { timeout: 20_000 });
    await until("the socket closed", () => kyro.sockets === 0, 15_000);

    // Sign out: the sign-in is forgotten (on the console too).
    const again = await openSettings(app, "models");
    await again.getByRole("button", { name: "More for kyro" }).click();
    await page.getByRole("menuitem", { name: /Sign out/ }).click();
    await until("signed out", () => !existsSync(signins) || readdirSync(signins).filter((f) => f.endsWith(".json")).length === 0, 20_000);
    expect(kyro.paths).toContain("POST /oauth/revoke");
    await expect(again.locator(".item").filter({ hasText: "kyro" }).first()).not.toContainText(/signed in as/i, { timeout: 20_000 });
  } finally {
    await kyro.stop();
    await upstream.stop();
  }
});

/** A server's row reads whole: no part of its account cut short, Test and
 * the menu beside the server's name (never on a line of their own), the
 * account beside the name at the usual size and under it at the smallest. */
async function rowReads(row: Locator, size: "usual" | "smallest"): Promise<void> {
  const r = await row.evaluate((el) => {
    const box = (s: string) => el.querySelector(s)!.getBoundingClientRect();
    const parts = [...el.querySelectorAll(".acct .part")].map((p) => ({ text: p.textContent, cut: p.scrollWidth > p.clientWidth + 1 }));
    return { sub: box(".item-sub").bottom, acts: box(".item-acts").top, acct: box(".acct").top, parts };
  });
  expect(r.parts.length, JSON.stringify(r)).toBeGreaterThan(0);
  expect(r.parts.filter((p) => p.cut), JSON.stringify(r)).toEqual([]);
  expect(r.parts.slice(1).every((p) => /^Sign-in ends \d{1,2} \w{3} \d{4}$/.test(p.text ?? "")), JSON.stringify(r)).toBe(true);
  expect(r.acts, JSON.stringify(r)).toBeLessThan(r.sub);
  if (size === "smallest") expect(r.acct, JSON.stringify(r)).toBeGreaterThanOrEqual(r.sub - 1);
  else expect(r.acct, JSON.stringify(r)).toBeLessThan(r.sub);
}
