// Settings › Appearance, Alerts, Keyboard and the window's own rows of
// Behaviour, in the real window: each change shows at once on the page and
// is saved where it belongs (the window's prefs.json, or the engine's
// settings.json for the rows that are Kyro's: alerts, the status bar
// command), and a changed shortcut works at once.

import { test, expect } from "../lib/fixtures.ts";
import { openSettings, row, said, settled, shot, waitPrefs, waitSettings, recordingEditor, editorOpened, readJSON, prefsFile } from "./settings-lib.ts";
import { join } from "node:path";
import { existsSync, mkdirSync, writeFileSync } from "node:fs";
import { until } from "../lib/env.ts";
import { catchCalls } from "./session-lib.ts";

test("appearance: theme, light or dark, motion, text size, density, status bar command", async ({ launch }) => {
  const app = await launch({ prefs: { theme: "dark" } });
  const page = app.page;
  const root = page.locator("html");
  const sec = await openSettings(app, "appearance", "Appearance");
  await shot(app, "appearance-dark-kyro");

  // The palette: a theme card, at once on the page and in prefs.json.
  const themes = sec.getByRole("radiogroup", { name: "Theme" });
  await themes.getByRole("radio", { name: /Mono/ }).click();
  await expect(root).toHaveAttribute("data-palette", "mono");
  await expect(themes.getByRole("radio", { name: /Mono/ })).toHaveAttribute("aria-checked", "true");
  await waitPrefs(app, (p) => p.palette === "mono");
  await shot(app, "appearance-mono");
  // Arrow keys move the choice.
  await themes.getByRole("radio", { name: /Mono/ }).press("ArrowRight");
  await expect(root).toHaveAttribute("data-palette", "ember");
  await waitPrefs(app, (p) => p.palette === "ember");
  await shot(app, "appearance-ember");

  // Light or dark.
  const theme = sec.getByRole("radiogroup", { name: "Light or dark" });
  await theme.getByRole("radio", { name: "Light" }).click();
  await expect(root).toHaveAttribute("data-theme", "light");
  await expect(root).toHaveAttribute("data-resolved", "light");
  await waitPrefs(app, (p) => p.theme === "light");
  const bg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  expect(bg).not.toBe("rgb(11, 19, 36)");
  await shot(app, "appearance-light-ember");
  await theme.getByRole("radio", { name: "Follow the system" }).click();
  await waitPrefs(app, (p) => p.theme === "system");
  await expect(root).not.toHaveAttribute("data-theme", /./);
  await theme.getByRole("radio", { name: "Dark" }).click();
  await expect(root).toHaveAttribute("data-resolved", "dark");
  await themes.getByRole("radio", { name: /Kyro/ }).click();
  await waitPrefs(app, (p) => p.theme === "dark" && p.palette === "kyro");

  // Motion.
  const motion = sec.getByRole("radiogroup", { name: "Motion" });
  await motion.getByRole("radio", { name: "Off" }).click();
  await expect(root).toHaveAttribute("data-motion", "off");
  await waitPrefs(app, (p) => p.motion === "off");
  await said(sec, "Motion");
  await shot(app, "appearance-motion-off");
  await motion.getByRole("radio", { name: "Reduced" }).click();
  await expect(root).toHaveAttribute("data-motion", "reduced");
  await waitPrefs(app, (p) => p.motion === "reduced");

  // Text size: the slider, with the keys.
  const size = sec.getByLabel("Text size");
  await size.focus();
  await size.press("ArrowRight");
  await size.press("ArrowRight");
  await waitPrefs(app, (p) => p.fontSize === 16);
  expect(await page.evaluate(() => document.documentElement.style.getPropertyValue("--kd-font-size"))).toBe("16px");
  await expect(row(sec, "Text size")).toContainText("16 px");

  // Density.
  await sec.getByRole("radiogroup", { name: "Density" }).getByRole("radio", { name: "Compact" }).click();
  await expect(root).toHaveAttribute("data-density", "compact");
  await waitPrefs(app, (p) => p.density === "compact");

  // The status bar command: the engine's row; its first line shows at the
  // status bar's right, and Turn off clears it.
  const cmd = sec.getByLabel("Status bar command");
  await cmd.fill("echo kd-status-line-ok");
  await row(sec, "Status bar command").getByRole("button", { name: "Save" }).click();
  await said(sec, "Status bar command");
  await waitSettings(app, (s) => s.status_command === "echo kd-status-line-ok");
  await expect(cmd).toHaveAttribute("placeholder", "echo kd-status-line-ok");
  await page.keyboard.press("Escape");
  await expect(page.getByText("kd-status-line-ok").first()).toBeVisible({ timeout: 25_000 });
  // The change is said beside its control in Settings, not in the conversation.
  await expect(page.getByRole("log", { name: "Conversation" })).not.toContainText("Status line");
  await shot(app, "appearance-status-line");
  const again = await openSettings(app, "appearance");
  await row(again, "Status bar command").getByRole("button", { name: "Turn off" }).click();
  await waitSettings(app, (s) => !s.status_command);
  await page.keyboard.press("Escape");
  await expect(page.getByText("kd-status-line-ok")).toHaveCount(0, { timeout: 15_000 });
});

test("your own theme: a Kyro Code theme file imported and chosen, its colour roles edited; a plugin's theme", async ({ launch }) => {
  const app = await launch({ prefs: { theme: "dark" } });
  const page = app.page;
  const root = page.locator("html");
  const token = (name: string) => page.evaluate((n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim(), name);
  // a plugin's theme, and a Kyro Code theme file to import
  const plug = join(app.home.dir, "plugins", "homelab-kit", "themes");
  mkdirSync(plug, { recursive: true });
  writeFileSync(join(plug, "homelab-night.json"), JSON.stringify({ name: "Homelab Night", window: { dark: { bg: "#101820", ok: "#9ad1a8", warn: "#e0b26a" } } }));
  const file = join(app.home.project, "dusk.json");
  writeFileSync(file, JSON.stringify({ name: "Dusk", colours: { accent: { dark: "#f4a460", light: "#a0522d" }, panel_bg: { dark: "#1a1410" } } }));
  const sec = await openSettings(app, "appearance", "Appearance");
  const themes = sec.getByRole("radiogroup", { name: "Theme", exact: true });
  await expect(sec.getByText("From plugins:")).toBeVisible();

  // Your own…: import a theme file; it is kept among yours and used at once.
  await themes.getByRole("radio", { name: /Your own/ }).click();
  await catchCalls(app, { PickFiles: [file] });
  await sec.getByRole("button", { name: "Import a theme file…" }).click();
  await waitPrefs(app, (p) => p.palette === "own:dusk");
  await expect(root).toHaveAttribute("data-palette", "own");
  await expect.poll(() => token("--accent")).toBe("#f4a460");
  expect(await token("--surface-1")).toBe("#1a1410");
  expect(existsSync(join(app.home.dir, "themes", "dusk.json"))).toBe(true);
  await expect(themes.getByRole("radio", { name: /Dusk/ })).toHaveAttribute("aria-checked", "true");
  await themes.scrollIntoViewIfNeeded();
  await shot(app, "appearance-your-own");

  // Its colour roles: the page's colour edited, saved in its file, drawn at once.
  await sec.getByRole("button", { name: "Edit its colour roles" }).click();
  const editor = sec.getByRole("form", { name: "The theme's colour roles" });
  await editor.getByLabel("Page").fill("#0a0a0a");
  await shot(app, "appearance-your-own-editor");
  await editor.getByRole("button", { name: "Save the theme" }).click();
  await expect.poll(() => token("--bg")).toBe("#0a0a0a");
  expect(readJSON(join(app.home.dir, "themes", "dusk.json"))?.window?.dark?.bg).toBe("#0a0a0a");
  expect(await token("--accent")).toBe("#f4a460");

  // A plugin's theme, from its row; then Kyro again.
  await sec.getByRole("button", { name: /Homelab Night/ }).click();
  await waitPrefs(app, (p) => p.palette === "own:homelab-night");
  await expect.poll(() => token("--bg")).toBe("#101820");
  await themes.getByRole("radio", { name: /Kyro/ }).click();
  await expect(root).toHaveAttribute("data-palette", "kyro");
  await waitPrefs(app, (p) => p.palette === "kyro");
  expect(await token("--bg")).not.toBe("#101820");
});

test("alerts: the engine's alerts row and the window's notifications", async ({ launch }) => {
  const app = await launch();
  const sec = await openSettings(app, "alerts", "Alerts");
  const alerts = sec.getByRole("radiogroup", { name: "Alerts" });
  await expect(alerts.getByRole("radio", { name: "Sound and notification" })).toHaveAttribute("aria-checked", "true");
  await alerts.getByRole("radio", { name: "Sound only" }).click();
  await said(sec, "Alerts");
  await waitSettings(app, (s) => s.alerts === "bell");
  await expect(alerts.getByRole("radio", { name: "Sound only" })).toHaveAttribute("aria-checked", "true");
  await settled(alerts);
  await alerts.getByRole("radio", { name: "Off" }).click();
  await waitSettings(app, (s) => s.alerts === "off");
  await settled(alerts);
  const notify = sec.getByRole("radiogroup", { name: "Notifications" });
  await notify.getByRole("radio", { name: "Always" }).click();
  await waitPrefs(app, (p) => p.notify === "always");
  await said(sec, "Notifications");
  await shot(app, "alerts");
  await notify.getByRole("radio", { name: "Never" }).click();
  await waitPrefs(app, (p) => p.notify === "never");
  await alerts.getByRole("radio", { name: "Sound and notification" }).click();
  await waitSettings(app, (s) => s.alerts === "on" || !s.alerts);
});

test("keys: a shortcut changed by pressing it works at once, a clash is named, Reset brings the old one back", async ({ launch }) => {
  const app = await launch();
  const page = app.page;
  const sec = await openSettings(app, "keyboard", "Keyboard");
  const table = sec.getByRole("table", { name: "Keyboard shortcuts" });
  const palette = table.getByRole("row").filter({ hasText: "Command palette" });
  await expect(palette).toContainText("Ctrl K");

  // Ctrl J is a new line in the message box: named as a clash, Esc keeps Ctrl K.
  await sec.getByRole("button", { name: "Change the keys for Command palette" }).click();
  await expect(sec.getByText("press the new keys")).toBeVisible();
  await page.keyboard.press("Control+j");
  await expect(sec.getByText(/Also used by: New line/)).toBeVisible();
  await shot(app, "keys-clash");
  await page.keyboard.press("Escape");
  await expect(sec.getByText(/Also used by/)).toHaveCount(0);
  expect(readJSON(prefsFile(app))?.keys?.palette ?? "").toBe("");

  // Another action's keys (Ctrl E, the work view) are named too.
  await sec.getByRole("button", { name: "Change the keys for Help" }).click();
  await page.keyboard.press("Control+e");
  await expect(sec.getByText(/Also used by: Work view/)).toBeVisible();
  await page.keyboard.press("Escape");

  // Ctrl Shift K: saved, shown with what it was.
  await sec.getByRole("button", { name: "Change the keys for Command palette" }).click();
  await page.keyboard.press("Control+Shift+k");
  await waitPrefs(app, (p) => p.keys?.palette === "Ctrl+Shift+K");
  await expect(palette).toContainText("was Ctrl K");
  await expect(sec.locator(".meta").first()).toContainText("1 changed");
  await shot(app, "keys-changed");

  // The new keys open the palette from the message box; the old ones no longer do.
  await page.keyboard.press("Escape");
  await expect(page.locator("[data-testid=settings]")).toHaveCount(0);
  // the title bar's search names them (Settings has no search field: design spec 8j)
  await expect(page.getByRole("button", { name: "Search or run a command" }).first()).toContainText("Ctrl Shift K");
  await app.composer().click();
  await page.keyboard.press("Control+k");
  await page.waitForTimeout(400);
  await expect(page.getByRole("dialog").getByText("/plan")).toHaveCount(0);
  await page.keyboard.press("Control+Shift+k");
  await expect(page.getByRole("dialog").getByText("/plan").first()).toBeVisible();
  await page.keyboard.press("Escape");

  // Reset.
  const again = await openSettings(app, "keyboard");
  await again.getByRole("button", { name: "Reset Command palette" }).click();
  await waitPrefs(app, (p) => !p.keys?.palette);
  await page.keyboard.press("Escape");
  await app.composer().click();
  await page.keyboard.press("Control+k");
  await expect(page.getByRole("dialog").getByText("/plan").first()).toBeVisible();
});

test("the window's rows: thinking, closing while Kyro works, unseen idle sessions, the editor", async ({ launch }) => {
  const app = await launch({ git: true, files: { "main.go": "package main\n" } });
  const page = app.page;
  const sec = await openSettings(app, "behaviour", "Behaviour");
  await sec.getByRole("radiogroup", { name: "Thinking" }).getByRole("radio", { name: "Full" }).click();
  await waitPrefs(app, (p) => p.thinking === "full");
  await said(sec, "Thinking");
  await sec.getByRole("radiogroup", { name: "Closing while Kyro works" }).getByRole("radio", { name: "Keep working in the background" }).click();
  await waitPrefs(app, (p) => p.closeWhileWorking === "background");
  await sec.getByRole("radiogroup", { name: "End unseen idle sessions after" }).getByRole("radio", { name: "1 h" }).click();
  await waitPrefs(app, (p) => p.idleSessionMinutes === 60);

  // The editor: a command with {file} and {line}, used to open a file.
  const ed = recordingEditor(join(app.home.root, "editor"));
  await sec.getByLabel("Editor").fill(ed.command);
  await row(sec, "Editor").getByRole("button", { name: "Save" }).click();
  await waitPrefs(app, (p) => p.editor === ed.command);
  await shot(app, "behaviour-window-rows");
  await app.call("OpenPath", { path: join(app.home.project, "main.go"), how: "editor", line: 1 });
  const opened = await until("the editor started", () => editorOpened(ed.log).at(-1));
  expect(opened.file.toLowerCase()).toBe(join(app.home.project, "main.go").toLowerCase());
  expect(opened.line).toBe("1");
  await page.keyboard.press("Escape");
});

test("search settings finds a row and jumps to it; the nav follows; Close and Esc go back", async ({ launch }) => {
  const app = await launch();
  const page = app.page;
  await openSettings(app);
  const nav = page.getByRole("navigation", { name: "Settings sections" });
  await nav.getByPlaceholder("Search settings").fill("status bar");
  const found = nav.getByRole("list", { name: "Settings found" });
  await expect(found.getByRole("button", { name: /Status bar command/ })).toBeVisible();
  await shot(app, "settings-search");
  await found.getByRole("button", { name: /Status bar command/ }).click();
  await expect(page.locator("section#set-appearance").getByLabel("Status bar command")).toBeInViewport({ timeout: 10_000 });
  await nav.getByPlaceholder("Search settings").fill("zzz-nothing");
  await expect(nav.getByText(/Nothing matches/)).toBeVisible();
  await nav.getByPlaceholder("Search settings").fill("");
  // The nav marks the section in view.
  await nav.locator('a[href="#set-keyboard"]').click();
  await expect(nav.locator('a[href="#set-keyboard"]')).toHaveAttribute("aria-current", "location", { timeout: 10_000 });
  await page.getByRole("button", { name: "Close settings" }).click();
  await expect(page.locator("[data-testid=settings]")).toHaveCount(0);
  await expect(app.composer()).toBeVisible();
});
