// Settings' engine boxes in the real window (kd-014 sweep, the owner's
// "add a connection"): one Esc closes the box only, never Settings with
// it; adding a server by address with no key, the key box answered with
// Enter, goes on to its name and saves it.

import { test, expect } from "../lib/fixtures.ts";
import { FakeModel } from "../lib/fake.ts";
import { script } from "./session-lib.ts";
import { dialog, drive, openSettings, waitSettings } from "./settings-lib.ts";

test("one Esc closes a Settings box and not Settings", async ({ launch }) => {
  const app = await launch({ script, prefs: { theme: "dark" } });
  const page = app.page;
  const settings = page.locator("[data-testid=settings]");
  const sec = await openSettings(app, "models");
  await sec.getByRole("button", { name: "Add a server" }).click();
  const box = page.locator("[data-testid=settings] dialog.kds-dialog[open]").last();
  await expect(box.locator("h2")).toHaveText(/Connect a model server/);
  await page.keyboard.press("Escape");
  await expect(box).toHaveCount(0);
  await expect(settings).toBeVisible();
  // the next Esc is Settings'
  await expect(sec.getByRole("button", { name: "Add a server" })).toBeEnabled({ timeout: 20_000 });
  await page.keyboard.press("Escape");
  await expect(settings).toBeHidden();
});

test("a server by address with an empty key, answered with Enter, is named and saved", async ({ launch }) => {
  const app = await launch({ script, prefs: { theme: "dark" } });
  const page = app.page;
  const second = await FakeModel.start({ models: [{ id: "second-model", context: 32768, loaded: true }], default: { reply: [{ text: "Second server." }] } });
  try {
    // Any server by address, no key: Enter in the empty key box goes on.
    const sec = await openSettings(app, "models");
    await sec.getByRole("button", { name: "Add a server" }).click();
    const seen = await drive(page, [
      { title: /Connect a model server/i, pick: /Any server by address/ },
      { title: /^Server address/i, text: second.url },
      { title: /^API key/i, text: "" },
      { title: /Name this server/i, text: "nokey" },
      { title: /^Choose a model/i, pick: /second-model/ },
      { title: /^Use .*for|Use it/i, pick: /./ },
    ]);
    expect(seen.map((b) => b.title).join(" / ")).toMatch(/API key.*Name this server/);
    const s = await waitSettings(app, (s) => s.providers?.some((p: any) => p.name === "nokey"), "the server saved by its name");
    expect(s.providers.find((p: any) => p.name === "nokey").base_url).toContain(new URL(second.url).host);
    await expect(sec.locator(".item").filter({ hasText: "nokey" })).toBeVisible();
    await expect(dialog(page)).not.toBeVisible();
  } finally {
    await second.stop();
  }
});
