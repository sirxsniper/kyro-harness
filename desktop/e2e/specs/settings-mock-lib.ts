// What the Settings mock specs share (mock-skills, mock-memory): a page in
// a theme and width, Settings opened at a section, screenshots to
// $KD_SHOTS, and the phone-width check that nothing scrolls sideways.

import { mkdirSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { expect } from "../lib/fixtures.ts";

export function shotsDir(fallback: string): string {
  const d = process.env.KD_SHOTS || fallback;
  mkdirSync(d, { recursive: true });
  return d;
}

export async function shot(page: Page, dir: string, name: string): Promise<void> {
  await page.screenshot({ path: join(dir, name + ".png"), timeout: 20_000 });
}

/** The mock in a theme, 1440 px wide; reduced motion, so dialogs and menus are drawn whole in the screenshots. */
export async function start(page: Page, mockURL: string, theme: "light" | "dark"): Promise<string[]> {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  await page.setViewportSize({ width: 1440, height: 920 });
  await page.emulateMedia({ colorScheme: theme, reducedMotion: "reduce" });
  await page.goto(mockURL);
  await expect(page.getByRole("textbox").first()).toBeVisible({ timeout: 20_000 });
  return errors;
}

export async function send(page: Page, text: string): Promise<void> {
  const box = page.getByRole("textbox").first();
  await box.fill(text);
  await box.press("Enter");
}

/** Opens Settings (Ctrl ,) at a section, by the nav's link. */
export async function openSection(page: Page, id: string): Promise<Locator> {
  if (!(await page.locator("[data-testid=settings]").isVisible().catch(() => false))) {
    await page.keyboard.press("Control+,");
    await expect(page.locator("[data-testid=settings]")).toBeVisible();
  }
  await page.getByRole("navigation", { name: "Settings sections" }).locator(`a[href="#set-${id}"]`).click();
  const sec = page.locator(`section#set-${id}`);
  await expect(sec.getByRole("heading", { level: 2 })).toBeVisible();
  return sec;
}

export async function closeSettings(page: Page): Promise<void> {
  await page.keyboard.press("Escape");
  await expect(page.locator("[data-testid=settings]")).toBeHidden();
}

/** A group of a section, by its caption. */
export const group = (sec: Locator, page: Page, name: string): Locator => sec.locator(".group").filter({ has: page.getByRole("heading", { name, exact: true }) });

/** Nothing scrolls sideways, in the page or the settings' own scroller, and nothing in the section runs past its
 * right edge (said by what runs past, the outermost first). */
export async function noSideScroll(page: Page, sec: Locator): Promise<void> {
  const r = await sec.evaluate((s: HTMLElement) => {
    const main = document.querySelector<HTMLElement>("[data-testid=settings] main")!;
    const edge = s.getBoundingClientRect().right;
    const wide: string[] = [];
    for (const el of s.querySelectorAll<HTMLElement>("*")) {
      if (wide.length >= 6) break;
      const b = el.getBoundingClientRect();
      if (b.width > 0 && b.right > edge + 1 && !el.parentElement?.closest("[data-wide]")) {
        el.dataset.wide = "1";
        wide.push(`${el.tagName.toLowerCase()}.${[...el.classList].join(".")} "${(el.textContent ?? "").trim().slice(0, 40)}" ${Math.round(b.right - edge)} px past`);
      }
    }
    for (const el of s.querySelectorAll<HTMLElement>("[data-wide]")) delete el.dataset.wide;
    // when the scroller itself is wider: what in it runs past its right edge (another section's)
    const outside: string[] = [];
    if (main.scrollWidth - main.clientWidth > 1) {
      const right = main.getBoundingClientRect().left + main.clientWidth;
      for (const el of main.querySelectorAll<HTMLElement>("*")) {
        if (outside.length >= 6) break;
        const b = el.getBoundingClientRect();
        if (b.width > 0 && b.right > right + 1 && !el.parentElement?.closest("[data-wide]")) {
          el.dataset.wide = "1";
          outside.push(`${el.closest("section")?.id ?? ""} ${el.tagName.toLowerCase()}.${[...el.classList].join(".")} "${(el.textContent ?? "").trim().slice(0, 40)}"`);
        }
      }
      for (const el of main.querySelectorAll<HTMLElement>("[data-wide]")) delete el.dataset.wide;
    }
    return { doc: document.scrollingElement!.scrollWidth - document.scrollingElement!.clientWidth, main: main.scrollWidth - main.clientWidth, wide, outside };
  });
  expect(r.wide, "what runs past the section's right edge").toEqual([]);
  expect(r.doc, "the page scrolls sideways").toBeLessThanOrEqual(1);
  expect(r.main, "the settings scroll sideways: " + r.outside.join("; ")).toBeLessThanOrEqual(1);
}
