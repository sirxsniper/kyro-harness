// The kd-014 review's window findings against the mock (the frontend in
// the installed Edge, headless): a long conversation's "Your messages" in
// the Sessions view scrolls to its last message.

import { test, expect } from "../lib/fixtures.ts";
import { start } from "./settings-mock-lib.ts";

test("the Sessions view's Your messages scrolls to a long conversation's last message", async ({ page, mockURL }) => {
  const errors = await start(page, mockURL, "dark");
  // short enough that the mock's three messages (one with a picture and a song) do not fit
  await page.setViewportSize({ width: 1440, height: 440 });
  await page.keyboard.press("Control+h");
  const view = page.getByRole("region", { name: "Sessions" });
  await expect(view).toBeVisible();
  await view.getByRole("option", { name: /Fix the login redirect/ }).click();
  const detail = view.getByRole("main", { name: "The session" });
  const timeline = detail.getByRole("list", { name: "Your messages" });
  await expect(timeline.locator("li")).toHaveCount(3);
  // the list is whole and the column scrolls (before: the list was cut at the column's foot, and nothing scrolled)
  const m = await detail.evaluate((el) => {
    const ol = el.querySelector("ol.timeline") as HTMLElement;
    return { client: el.clientHeight, scroll: el.scrollHeight, ol: ol.clientHeight, olScroll: ol.scrollHeight };
  });
  expect(m.ol, JSON.stringify(m)).toBe(m.olScroll);
  expect(m.scroll, JSON.stringify(m)).toBeGreaterThan(m.client);
  await detail.hover();
  await page.mouse.wheel(0, 4000);
  const last = timeline.locator("li").last();
  await expect(last.getByRole("button", { name: "Rewind to before" })).toBeInViewport();
  expect(errors).toEqual([]);
});
