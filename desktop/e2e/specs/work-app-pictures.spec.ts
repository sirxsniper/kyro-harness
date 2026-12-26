// Pictures in the real window: the model builds a page and pictures it at
// both widths with the screenshot tool (a real headless browser, no GPU),
// then writes what it saw (seen:, wrong:, missing:). The Pictures tab shows
// the proof gallery with each review, a picture whose review names a fault
// is no proof, the filters, what is not pictured yet, and the viewer; the
// pictures are real files the window serves.

import { existsSync, statSync } from "node:fs";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { catchCalls, rightTab, shot, turn, waitCaught } from "./work-lib.ts";

const page1 =
  "<!doctype html><html><head><title>Demo</title></head><body style='font-family:sans-serif;margin:40px;background:#fff'>" +
  "<h1>Hello page</h1><button style='background:#2563eb;color:#fff;padding:12px 20px;border:0;border-radius:8px'>Blue button</button></body></html>\n";

const images = (n: number) => `Images from the tool calls above:\\s*#${n} index\\.html`;

const script: Script = {
  models: [{ id: "fake-model", context: 131072, loaded: true, vision: true }],
  turns: [
    // Turn 1: the page, a wide and a narrow picture, and a review of each.
    { name: "page", match: { user: "(?i)build the page" }, reply: [{ tool: "write_file", args: { file_path: "index.html", content: page1 } }] },
    { name: "wide", match: { tool: "write_file" }, reply: [{ tool: "screenshot", args: { url: "index.html", width: 1280, height: 800, wait_ms: 200 } }] },
    { name: "narrow", match: { user: images(1) }, reply: [{ tool: "screenshot", args: { url: "index.html", width: 390, height: 844, wait_ms: 200 } }] },
    {
      name: "review",
      match: { user: images(2) },
      reply: [{ text: "#1\nseen: the heading Hello page and the blue button\nwrong: none\nmissing: none\n\n#2\nseen: the heading and the button, narrow\nwrong: none\nmissing: none\n\nThe page is built." }],
    },
    // Turn 2: a change, one wide picture, and a review that names a fault.
    { name: "change", match: { user: "(?i)make the button red" }, reply: [{ tool: "edit", args: { file_path: "index.html", old_string: "#2563eb", new_string: "#dc2626" } }] },
    { name: "wide2", match: { tool: "edit" }, reply: [{ tool: "screenshot", args: { url: "index.html", width: 1280, height: 800, wait_ms: 200 } }] },
    {
      name: "fault",
      match: { user: images(3) },
      reply: [{ text: "#3\nseen: the heading Hello page\nwrong: the button is still blue\nmissing: the footer\n\nNot verified: the button did not change." }],
    },
  ],
  default: { reply: [{ text: "Not verified: {{user}}" }] },
};

interface Picture {
  sha: string;
  path?: string;
  number?: number;
  place?: string;
  size?: string;
  reviewed?: boolean;
  no_proof?: string;
  review?: { seen: string; wrong: string; missing: string };
  turn: number;
}

/** The session's pictures, as the core's desktop part has them. */
async function pictures(app: App, id: string): Promise<Picture[]> {
  return (await app.transcript(id)).state.desktop?.pictures ?? [];
}

test("pictures: the proof gallery with each review, a fault named, the filters, what is missing and the viewer", async ({ launch }) => {
  const app = await launch({ script, git: true, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await catchCalls(app, ["OpenPath"]);

  // Turn 1: two pictures, both reviewed as seen.
  await turn(app, id, "build the page", { ms: 60_000 });
  await expect.poll(async () => (await pictures(app, id)).filter((p) => p.reviewed).length, { timeout: 20_000 }).toBe(2);
  const first = await pictures(app, id);
  const byNumber = (n: number) => first.find((p) => p.number === n)!;
  expect(byNumber(1).size).toMatch(/1280/);
  expect(byNumber(2).size).toMatch(/390/);
  expect(byNumber(1).review?.seen).toBe("the heading Hello page and the blue button");
  expect(byNumber(2).review?.seen).toBe("the heading and the button, narrow");
  for (const p of first) {
    expect(p.no_proof ?? "").toBe("");
    expect(existsSync(p.path!)).toBe(true);
    expect(statSync(p.path!).size).toBeGreaterThan(1000);
  }
  // The window serves each picture: a PNG of the page's width.
  const served = await page.evaluate(async (sha) => {
    const r = await fetch("/kd/blob/" + sha);
    const b = await createImageBitmap(await r.blob());
    return { type: r.headers.get("content-type"), w: b.width };
  }, byNumber(1).sha);
  expect(served.type).toContain("image/png");
  expect(served.w).toBe(1280);

  // The turn's proof says it was pictured.
  const end = (await app.transcript(id)).items.findLast((it) => it.kind === "turn_end")!;
  expect(end.fields.outcome).toBe("done");

  // The Pictures tab: two cards, Seen, with what the model wrote.
  const panel = await rightTab(app, "Pictures");
  await expect(panel.locator("h2.title")).toContainText("2 pictures");
  const cards = panel.locator("article.card");
  await expect(cards).toHaveCount(2);
  await expect(cards.locator(".badge")).toHaveText(["Seen", "Seen"]);
  await expect(panel.getByRole("button", { name: /Open picture #1 index\.html · 1280×800/ })).toBeVisible();
  await expect(cards.filter({ hasText: "#1 index.html" }).locator(".said")).toHaveText(/Seen: the heading Hello page and the blue button/);
  await expect.poll(async () => await cards.first().locator("img").evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth), { timeout: 10_000 }).toBeGreaterThan(0);
  await shot(app, "work-pictures-01-gallery-seen");

  // Turn 2: one picture whose review names a fault: no proof.
  await turn(app, id, "make the button red", { ms: 60_000 });
  await expect.poll(async () => (await pictures(app, id)).find((p) => p.number === 3)?.review?.wrong ?? "", { timeout: 20_000 }).toBe("the button is still blue");
  const third = (await pictures(app, id)).find((p) => p.number === 3)!;
  expect(third.review?.missing).toBe("the footer");
  expect(third.no_proof).toBe("its review names something wrong or missing");
  expect(third.reviewed ?? false).toBe(false);

  await expect(panel.locator("h2.title")).toContainText("3 pictures");
  await expect(panel.getByRole("note")).toContainText("A picture with something wrong is no proof until it is fixed and pictured again.");
  const card3 = cards.filter({ hasText: "#3 index.html" });
  await expect(card3.locator(".badge")).toHaveText("Wrong");
  await expect(card3.locator(".said")).toHaveText([/Wrong: the button is still blue/, /Missing: the footer/, /Seen: the heading Hello page/]);
  await shot(app, "work-pictures-02-gallery-wrong");

  // The filters: Seen (the two), Wrong (the third), Missing (the third, by its missing line).
  const filters = panel.getByRole("radiogroup", { name: "Show pictures" });
  await filters.getByRole("radio", { name: "Seen" }).click();
  await expect(cards).toHaveCount(2);
  await expect(panel.getByRole("note")).toHaveCount(0);
  await filters.getByRole("radio", { name: "Wrong" }).click();
  await expect(cards).toHaveCount(1);
  await expect(cards.first()).toContainText("#3 index.html");
  await filters.getByRole("radio", { name: "Missing" }).click();
  await expect(cards).toHaveCount(1);
  await shot(app, "work-pictures-03-filter-missing");
  await filters.getByRole("radio", { name: "All" }).click();
  await expect(cards).toHaveCount(3);

  // The viewer: the picture, its review, ← → through them, Open, Esc.
  await card3.getByRole("button", { name: /Open picture/ }).click();
  const viewer = page.getByRole("dialog", { name: "Picture viewer" });
  await expect(viewer).toBeVisible();
  await expect(viewer.locator(".cap")).toHaveText(/#3 index\.html · 1280×800/);
  await expect(viewer.locator(".review")).toContainText("Wrong");
  await expect(viewer.locator(".review")).toContainText("No proof until it is fixed and pictured again.");
  await expect.poll(async () => await viewer.locator("img").evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth), { timeout: 10_000 }).toBe(1280);
  await shot(app, "work-pictures-04-viewer");
  const index = await viewer.locator(".top .kdp-meta").innerText();
  await page.keyboard.press("ArrowRight");
  await expect(viewer.locator(".top .kdp-meta")).not.toHaveText(index);
  await page.keyboard.press("ArrowLeft");
  await expect(viewer.locator(".top .kdp-meta")).toHaveText(index);
  await viewer.getByRole("button", { name: "Show in folder" }).click();
  const opened = await waitCaught(app, "OpenPath");
  expect(opened.path).toBe(third.path);
  expect(opened.how).toBe("reveal");
  await page.keyboard.press("Escape");
  await expect(viewer).toBeHidden();
});
