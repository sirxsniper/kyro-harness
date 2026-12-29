// A conversation opened again in the real window (kd-014 sweep, the
// owner's reopened chat read as one wall of raw text): its "Reopened"
// history draws Kyro's replies as Markdown (headings, lists, a table,
// code) and your messages with their lines, and counts "1 turn".

import { test, expect } from "../lib/fixtures.ts";
import { FakeModel } from "../lib/fake.ts";
import { script, shot } from "./session-lib.ts";

test("a reopened conversation: replies as Markdown, messages with their lines, 1 turn", async ({ launch }) => {
  test.setTimeout(180_000);
  const fake = await FakeModel.start(script);
  try {
    const a = await launch({ fake, script, prefs: { theme: "dark", onStart: "reopen" } });
    await a.sendMessage("markdown please\nwith a second line");
    await a.waitForText("Release notes");
    await a.page.waitForTimeout(800);
    await a.quit({ keep: true });

    const b = await launch({ fake, home: a.home, folder: false, waitReady: true });
    const page = b.page;
    const hist = page.getByRole("log", { name: "Conversation" }).locator('[data-kind="history"]');
    await expect(hist).toBeVisible({ timeout: 30_000 });
    await expect(hist.locator(".divider")).toHaveText(/Reopened · 1 turn$/);
    const md = hist.locator(".hreply .md").first();
    await expect(md.getByRole("heading", { name: "Release notes" })).toBeVisible();
    await expect(md.getByRole("heading", { name: "Steps" })).toBeVisible();
    await expect(md.locator("ol li")).toHaveCount(2);
    await expect(md.getByRole("table")).toContainText("alpha");
    await expect(md.locator("pre code")).toContainText("package main");
    expect(await md.innerText()).not.toContain("**");
    // your message keeps its line break
    const user = hist.locator(".huser").first();
    expect(await user.evaluate((el) => getComputedStyle(el).whiteSpace)).toBe("pre-wrap");
    expect((await user.innerText()).split("\n").map((l) => l.trim())).toEqual(["markdown please", "with a second line"]);
    await shot(b, "reopened-markdown");
  } finally {
    await fake.stop();
  }
});
