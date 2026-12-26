// Settings › Models' Kyro console sign-in and Remote control, in the real
// window against a fake Kyro console: a server set up with a key signs in
// with the account (the device code in the Settings dialog, confirmed on
// the console), remote control turns on (the console's socket: hello,
// ready with the session's address), the address shows as a QR code and
// can be copied, and turns off again; Sign out forgets the sign-in.

import { existsSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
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
