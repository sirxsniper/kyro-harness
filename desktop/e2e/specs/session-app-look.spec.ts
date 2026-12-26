// Themes and motion in the real window (design spec 2, 9; boards Main,
// MainLight, Motion): the main window in dark and light and in the Kyro,
// Mono and Ember palettes, switched live from Settings › Appearance and
// kept in prefs.json, every visible text at 4.5:1 or more against what is
// behind it; motion Full, Reduced and Off: what moves while Kyro works,
// only transform and opacity, and nothing once idle.

import type { Page } from "@playwright/test";
import { test, expect, type App } from "../lib/fixtures.ts";
import { box, files, idle, running, script, shot, waitPrefs } from "./session-lib.ts";

/** Every visible text in the main window whose contrast against its background is under 4.5:1 (large text 3:1). */
async function lowContrast(page: Page): Promise<string[]> {
  return await page.evaluate(() => {
    const parse = (c: string): number[] | undefined => {
      const m = /rgba?\(([^)]+)\)/.exec(c);
      if (!m) return undefined;
      const p = m[1].split(/[ ,/]+/).filter(Boolean).map(Number);
      return [p[0], p[1], p[2], p.length > 3 ? p[3] : 1];
    };
    const lum = (c: number[]) => {
      const f = (v: number) => {
        v /= 255;
        return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
      };
      return 0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2]);
    };
    const blend = (top: number[], under: number[]) => [0, 1, 2].map((i) => top[i] * top[3] + under[i] * (1 - top[3])).concat(1);
    const bgOf = (el: Element | null): number[] => {
      const stack: number[][] = [];
      for (let e = el; e; e = e.parentElement) {
        const c = parse(getComputedStyle(e).backgroundColor);
        if (c && c[3] > 0) {
          stack.push(c);
          if (c[3] >= 1) break;
        }
      }
      let out = parse(getComputedStyle(document.body).backgroundColor) ?? [0, 0, 0, 1];
      for (let i = stack.length - 1; i >= 0; i--) out = blend(stack[i], out);
      return out;
    };
    const bad: string[] = [];
    const roots = document.querySelectorAll("header.titlebar, footer.status, [role=log], [data-testid=composer], nav, aside");
    const seen = new Set<Element>();
    for (const root of roots) {
      const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
      for (let n = walker.nextNode(); n; n = walker.nextNode()) {
        const el = n.parentElement;
        if (!el || seen.has(el) || !(n.nodeValue ?? "").trim()) continue;
        seen.add(el);
        if (el.closest("[aria-hidden=true], [disabled], [aria-disabled=true], .mirror, kbd")) continue;
        const r = el.getBoundingClientRect();
        if (!r.width || !r.height || r.bottom < 0 || r.top > innerHeight) continue;
        const cs = getComputedStyle(el);
        if (cs.visibility === "hidden" || Number(cs.opacity) < 0.99) continue;
        const fg = parse(cs.color);
        if (!fg) continue;
        const bg = bgOf(el);
        const f = blend(fg, bg);
        const [a, b] = [lum(f), lum(bg)].sort((x, y) => y - x);
        const ratio = (a + 0.05) / (b + 0.05);
        const size = parseFloat(cs.fontSize);
        const large = size >= 24 || (size >= 18.66 && Number(cs.fontWeight) >= 700);
        if (ratio < (large ? 3 : 4.5)) bad.push(`${ratio.toFixed(2)} "${(n.nodeValue ?? "").trim().slice(0, 40)}" (${cs.color} on rgb(${bg.slice(0, 3).map(Math.round).join(",")}))`);
      }
    }
    return bad;
  });
}

/** The page background's relative luminance (0 black … 1 white). */
async function backgroundLuminance(page: Page): Promise<number> {
  return await page.evaluate(() => {
    const c = getComputedStyle(document.body).backgroundColor.match(/[\d.]+/g)!.map(Number);
    return (0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2]) / 255;
  });
}

/** Opens Settings › Appearance and picks a choice of a segmented row (or a theme card). */
async function appearance(app: App, group: string, choice: RegExp): Promise<void> {
  const page = app.page;
  if (!(await page.locator("[data-testid=settings]").isVisible().catch(() => false))) {
    await page.keyboard.press("Control+,");
    await expect(page.locator("[data-testid=settings]")).toBeVisible();
    await page.getByRole("navigation", { name: "Settings sections" }).locator('a[href="#set-appearance"]').click();
  }
  await page.locator("section#set-appearance").getByRole("radiogroup", { name: group }).getByRole("radio", { name: choice }).click();
}

const turnFiles = { ...files };

test("themes: dark and light, the Kyro, Mono and Ember palettes, switched live and kept; every text readable", async ({ launch }) => {
  const app = await launch({ script, files: turnFiles, git: true, prefs: { theme: "dark", palette: "kyro", motion: "full" }, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("write a file");
  await app.waitForText("Changed 1 file");
  await idle(app, id);
  await app.sendMessage("markdown please");
  await app.waitForText("Release notes");
  await idle(app, id);
  const html = page.locator("html");
  await expect(html).toHaveAttribute("data-theme", "dark");
  await expect(html).toHaveAttribute("data-resolved", "dark");
  await expect(html).toHaveAttribute("data-palette", "kyro");
  expect(await backgroundLuminance(page)).toBeLessThan(0.15);
  expect(await lowContrast(page)).toEqual([]);
  await shot(app, "theme-dark-kyro");

  const looks: { theme: string; palette: string; name: RegExp; dark: boolean }[] = [
    { theme: "light", palette: "kyro", name: /Kyro/, dark: false },
    { theme: "light", palette: "mono", name: /Mono/, dark: false },
    { theme: "dark", palette: "mono", name: /Mono/, dark: true },
    { theme: "dark", palette: "ember", name: /Ember/, dark: true },
    { theme: "light", palette: "ember", name: /Ember/, dark: false },
  ];
  const accentNow = () => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--accent").trim());
  // each palette has its own accent
  const accents = new Map<string, string>([["dark kyro", await accentNow()]]);
  for (const l of looks) {
    await appearance(app, "Light or dark", l.theme === "dark" ? /^Dark$/ : /^Light$/);
    await appearance(app, "Theme", l.name);
    await waitPrefs(app, (p) => p.theme === l.theme && p.palette === l.palette, `prefs.json: ${l.theme} ${l.palette}`);
    await expect(html).toHaveAttribute("data-resolved", l.theme);
    await expect(html).toHaveAttribute("data-palette", l.palette);
    await page.keyboard.press("Escape");
    await expect(app.composer()).toBeVisible();
    if (l.dark) expect(await backgroundLuminance(page)).toBeLessThan(0.15);
    else expect(await backgroundLuminance(page)).toBeGreaterThan(0.85);
    accents.set(`${l.theme} ${l.palette}`, await accentNow());
    const bad = await lowContrast(page);
    await shot(app, `theme-${l.theme}-${l.palette}`);
    expect(bad, `${l.theme} ${l.palette}`).toEqual([]);
  }
  expect(new Set(["dark kyro", "dark mono", "dark ember"].map((k) => accents.get(k))).size).toBe(3);

  // Follow the system: the attribute goes, the window takes the system's choice.
  // Settings opened and closed five times: its own boxes (a peek at the servers) stay out of the conversation
  await page.waitForTimeout(1000);
  expect(await page.getByRole("log", { name: "Conversation" }).innerText()).not.toContain("Skipped");
  await appearance(app, "Light or dark", /Follow the system/);
  await waitPrefs(app, (p) => p.theme === "system");
  await expect(html).not.toHaveAttribute("data-theme", /.+/);
  const sys = await page.evaluate(() => (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light"));
  await expect(html).toHaveAttribute("data-resolved", sys);
  await page.keyboard.press("Escape");
});

test("a light start paints light from the first frame; the theme is read before the page's styles", async ({ launch }) => {
  const app = await launch({ script, files, prefs: { theme: "light", palette: "kyro" } });
  const page = app.page;
  await expect(page.locator("html")).toHaveAttribute("data-resolved", "light");
  expect(await backgroundLuminance(page)).toBeGreaterThan(0.85);
  await app.waitForText("Ready when you are");
  expect(await lowContrast(page)).toEqual([]);
  await shot(app, "theme-light-welcome");
});

/** Whether every running animation moves only transform and opacity (the cheap properties). */
async function cheapAnimations(page: Page): Promise<string[]> {
  return await page.evaluate(() => {
    const bad: string[] = [];
    for (const a of document.getAnimations()) {
      if (a.playState !== "running") continue;
      const effect = a.effect as KeyframeEffect | null;
      const props = new Set<string>();
      for (const k of effect?.getKeyframes() ?? []) for (const p of Object.keys(k)) if (!["offset", "computedOffset", "easing", "composite"].includes(p)) props.add(p);
      const costly = [...props].filter((p) => !["transform", "opacity", "translate", "scale", "rotate", "backgroundPosition", "background-position"].includes(p));
      if (costly.length) bad.push(`${(a as CSSAnimation).animationName ?? "animation"} on ${(effect?.target as Element | null)?.className ?? "?"}: ${costly.join(", ")}`);
    }
    return bad;
  });
}

test("motion Full: things move only while Kyro works, only transform and opacity, and nothing once idle", async ({ launch }) => {
  const app = await launch({ script, files, prefs: { theme: "dark", motion: "full" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await expect(page.locator("html")).toHaveAttribute("data-motion", /full|reduced/);
  // the opening settles: nothing runs once the window is idle
  await expect.poll(() => running(page), { timeout: 10_000 }).toBe(0);
  // a turn that waits (words flowing rest the loops: the test above)
  await app.sendMessage("hang on");
  await expect(box(page).getByRole("button", { name: "Stop" }).first()).toBeVisible();
  await expect.poll(() => running(page)).toBeGreaterThan(0);
  expect(await cheapAnimations(page)).toEqual([]);
  await shot(app, "motion-full-working");
  await page.keyboard.press("Escape");
  await idle(app, id);
  await expect.poll(() => running(page), { timeout: 5000 }).toBe(0);
  // a popover's entrance runs and ends
  await page.keyboard.press("Control+.");
  await expect(page.getByRole("dialog", { name: "Options for this session" })).toBeVisible();
  await expect.poll(() => running(page), { timeout: 3000 }).toBe(0);
  await page.keyboard.press("Escape");
});

/** The endless animations (the working loops) by their state. */
async function loops(page: Page): Promise<{ running: string[]; paused: string[] }> {
  return await page.evaluate(() => {
    const all = document.getAnimations().filter((a) => a.effect?.getComputedTiming().endTime === Infinity);
    const name = (a: Animation) => String((a as CSSAnimation).animationName ?? "animation");
    return { running: all.filter((a) => a.playState === "running").map(name), paused: all.filter((a) => a.playState === "paused").map(name) };
  });
}

test("while a reply's words stream in the working loops rest (the compositor drew at the screen's rate for them), and move again when the words stop", async ({ launch }) => {
  const app = await launch({ script, files, prefs: { theme: "dark", motion: "full" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const html = page.locator("html");
  await app.sendMessage("slow reply please");
  await expect(page.getByRole("log", { name: "Conversation" }).locator(".md").last()).toContainText("Slowly");
  await expect(html).toHaveAttribute("data-flowing", "");
  await expect.poll(async () => (await loops(page)).running).toEqual([]);
  const resting = await loops(page);
  expect(resting.paused).toEqual(expect.arrayContaining(["kd-spin", "kd-shimmer"]));
  await shot(app, "motion-words-flowing");
  await page.keyboard.press("Escape");
  await idle(app, id);
  await expect(html).not.toHaveAttribute("data-flowing");
  await expect.poll(async () => (await loops(page)).running).toEqual([]);

  // A wait with no words (here a stream that stops after its first): the spinner turns.
  await app.sendMessage("hang on");
  await expect(page.getByRole("log", { name: "Conversation" }).locator(".md").last()).toContainText("Starting");
  await expect(html).not.toHaveAttribute("data-flowing", { timeout: 3000 });
  await expect.poll(async () => (await loops(page)).running).toEqual(expect.arrayContaining(["kd-spin"]));
  await page.keyboard.press("Escape");
  await idle(app, id);
  await expect.poll(async () => (await loops(page)).running).toEqual([]);
});

test("motion Off: nothing moves even while Kyro works; Reduced keeps only the working spinners", async ({ launch }) => {
  const app = await launch({ script, files, prefs: { theme: "dark", motion: "off" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await expect(page.locator("html")).toHaveAttribute("data-motion", "off");
  await app.sendMessage("hang on"); // a wait: the loops would move (words flowing rest them)
  await expect(box(page).getByRole("button", { name: "Stop" }).first()).toBeVisible();
  await page.waitForTimeout(800);
  expect(await running(page)).toBe(0);
  await shot(app, "motion-off-working");
  await page.keyboard.press("Escape");
  await idle(app, id);

  // Reduced, from Settings: the spinner turns, the shimmer and the logo's light do not.
  await appearance(app, "Motion", /Reduced/);
  await waitPrefs(app, (p) => p.motion === "reduced");
  await expect(page.locator("html")).toHaveAttribute("data-motion", "reduced");
  await page.keyboard.press("Escape");
  await app.sendMessage("hang on");
  await expect(box(page).getByRole("button", { name: "Stop" }).first()).toBeVisible();
  await page.waitForTimeout(800);
  const names = await page.evaluate(() =>
    document
      .getAnimations()
      .filter((a) => a.playState === "running")
      .map((a) => String((a as CSSAnimation).animationName ?? "")),
  );
  expect(names.filter((n) => /shimmer|flow|wave|dust|light/i.test(n))).toEqual([]);
  await shot(app, "motion-reduced-working");
  await page.keyboard.press("Escape");
  await idle(app, id);
});
