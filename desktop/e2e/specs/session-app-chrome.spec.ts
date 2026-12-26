// The window's chrome in the real window (design spec 5b, 5g, 8i; boards
// Main, Dialogs): the title bar's words and buttons, the native window
// title Windows shows (taskbar, Alt Tab) following the session (idle,
// working, needs you), maximise, restore and minimise as Windows sees
// them, and the status bar: every segment a button that does what it
// says, its state words, chips and the weekly allowance.

import { execFileSync } from "node:child_process";
import { hostname } from "node:os";
import { test, expect, type App } from "../lib/fixtures.ts";
import { control, escape, files, idle, script, shot, waitTitle } from "./session-lib.ts";

const dark = { theme: "dark", motion: "full" };

/** Whether Windows has the app's window maximised and minimised (IsZoomed, IsIconic). */
function placement(app: App): { zoomed: boolean; iconic: boolean } {
  const ps = `Add-Type -Namespace KdW -Name U -MemberDefinition '[DllImport("user32.dll")] public static extern bool IsZoomed(IntPtr h); [DllImport("user32.dll")] public static extern bool IsIconic(IntPtr h);'; $h=(Get-Process -Id ${app.pid}).MainWindowHandle; "$([KdW.U]::IsZoomed($h)) $([KdW.U]::IsIconic($h))"`;
  const out = execFileSync("powershell", ["-NoProfile", "-Command", ps], { encoding: "utf8", windowsHide: true, timeout: 20_000 }).trim();
  const [z, i] = out.split(/\s+/);
  return { zoomed: z === "True", iconic: i === "True" };
}

test("the window title follows the session: its name, Working while Kyro works, Needs you for a card", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const bar = page.locator("header.titlebar");
  await expect(bar).toContainText("Kyro Desktop");
  await waitTitle(app, /^(project|New session|.+) — Kyro Desktop$/);

  // Working: the title bar's word and the native title.
  await app.sendMessage("slow reply please");
  await expect(bar.locator(".state.working")).toHaveText("Working");
  await expect(bar).toContainText("slow reply please · project");
  const working = await waitTitle(app, /^Working( · [^·]+)? · slow reply please — Kyro Desktop$/);
  expect(working).toContain("Kyro Desktop");
  await shot(app, "chrome-title-working");
  await page.keyboard.press("Escape");
  await idle(app, id);
  await waitTitle(app, /^slow reply please — Kyro Desktop$/);
  await expect(bar.locator(".state")).toHaveCount(0);

  // Needs you: a card waits.
  await app.sendMessage("ask me which colour");
  await expect(bar.locator(".state.needs_you")).toHaveText("Needs you");
  await waitTitle(app, /^Needs you · .+ — Kyro Desktop$/);
  await shot(app, "chrome-title-needs-you");
  await page.waitForTimeout(800);
  await page.getByRole("radio").filter({ hasText: /^\s*1\s/ }).first().click();
  await idle(app, id);
  await waitTitle(app, /^[^·]+ — Kyro Desktop$/);
  // Settings names itself in the title bar.
  await page.keyboard.press("Control+,");
  await expect(bar).toContainText("Settings");
  await page.keyboard.press("Escape");
});

test("the title bar: the search opens the palette, maximise and restore, a double click, minimise and back", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const bar = page.locator("header.titlebar");
  await expect(bar.getByRole("button", { name: "Search or run a command" })).toContainText("Ctrl K");
  await bar.getByRole("button", { name: "Search or run a command" }).click();
  await expect(page.getByRole("dialog", { name: "Command palette" })).toBeVisible();
  await page.keyboard.press("Escape");

  const start = placement(app);
  expect(start.iconic).toBe(false);
  // Maximise, as Windows sees it; the button turns to Restore.
  if (!start.zoomed) {
    await bar.getByRole("button", { name: "Maximise" }).click();
    await expect.poll(() => placement(app).zoomed).toBe(true);
  }
  await expect(bar.getByRole("button", { name: "Restore" })).toBeVisible();
  await shot(app, "chrome-title-bar-maximised");
  await bar.getByRole("button", { name: "Restore" }).click();
  await expect.poll(() => placement(app).zoomed).toBe(false);
  await expect(bar.getByRole("button", { name: "Maximise" })).toBeVisible();
  // A double click on the bar maximises, again restores.
  await bar.locator(".left").dblclick();
  await expect.poll(() => placement(app).zoomed).toBe(true);
  await bar.locator(".left").dblclick();
  await expect.poll(() => placement(app).zoomed).toBe(false);
  // Minimise: the window goes to the taskbar; starting the app again brings it back.
  await bar.getByRole("button", { name: "Minimise" }).click();
  await expect.poll(() => placement(app).iconic).toBe(true);
  await app.front();
  await expect.poll(() => placement(app).iconic, { timeout: 15_000 }).toBe(false);
  await expect(app.composer()).toBeVisible();
  // the window's place is kept for the next start
  await expect.poll(async () => (await app.call("Boot"))?.prefs?.window?.known).toBe(true);
});

test("the status bar: mode, model, context, cache, branch, the machine and the state words, each a button that works", async ({ launch }) => {
  const app = await launch({ script, files, git: true, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const status = page.getByRole("contentinfo", { name: "Status" });
  await expect(status).toContainText("ASK");
  await expect(status).toContainText("fake-model");
  await expect(status).toContainText(/ready/);
  await expect(status).toContainText("main");
  await shot(app, "chrome-status-bar");

  // The mode pill cycles Ask → Auto → Bypass → Ask, as Shift Tab does.
  const pill = status.getByRole("button", { name: /^Mode: / });
  await pill.click();
  await expect.poll(() => control(app, id, "mode")).toBe("auto");
  await expect(status).toContainText("AUTO");
  await pill.click();
  await expect.poll(() => control(app, id, "mode")).toBe("bypass");
  await expect(status).toContainText("BYPASS");
  await pill.click();
  await expect.poll(() => control(app, id, "mode")).toBe("ask");

  // The model opens Options on the model flyout.
  await status.getByRole("button", { name: /fake-model/ }).click();
  await expect(page.getByRole("dialog", { name: "Choose a model" })).toBeVisible();
  await escape(page, 2);

  // A turn: the context meter, the cache, the speed of the last reply.
  await app.sendMessage("hello there");
  await app.waitForText("Fake reply to: hello there");
  await idle(app, id);
  const meter = status.getByRole("button", { name: /^Context: / });
  // a 131,072-token window is 128k, as the engine and the design write windows (262,144 is "256k")
  await expect(meter).toContainText(/\/ 128k/);
  await expect(meter).toContainText(/left|compacts next/);
  await meter.click();
  await expect(page.getByRole("dialog", { name: "Context" })).toBeVisible();
  await escape(page);
  await expect(status).toContainText(/ready/);

  // The branch opens the right panel on Changes.
  await status.getByRole("button", { name: "main" }).click();
  await expect(page.getByRole("tab", { name: /Changes/ }).first()).toHaveAttribute("aria-selected", "true");

  // The machine's meters (sampled only for the session looked at) open This computer.
  const machine = status.getByRole("button", { name: "This computer's load" });
  await expect(machine).toBeVisible({ timeout: 15_000 });
  await machine.click();
  const pop = page.getByRole("dialog", { name: "This computer" });
  await expect(pop).toContainText("CPU");
  await expect(pop).toContainText("RAM");
  // the computer's name with its system: "MATRIX · Windows 11"
  await expect(pop).toContainText(hostname().split(".")[0] + " · ");
  await shot(app, "chrome-status-machine");
  await page.keyboard.press("Escape");
  await expect(pop).toBeHidden();

  // Working: the state says writing with its speed; waiting for an answer while a card asks.
  await app.sendMessage("slow reply please");
  await expect(status).toContainText(/writing\s*[\d.]+\s*tok\/s|working|thinking/);
  await page.keyboard.press("Escape");
  await idle(app, id);
  await app.sendMessage("ask me which colour");
  await expect(status).toContainText("waiting for your answer");
  await page.waitForTimeout(800);
  await page.keyboard.press("Escape");
  await idle(app, id);
});

test("the status bar's chips: jobs, Bypass's unasked count, the weekly allowance with its reset", async ({ launch }) => {
  const reset = Math.floor(Date.now() / 1000) + 2 * 86400;
  const app = await launch({
    script: {
      ...script,
      turns: [
        { name: "week", match: { user: "(?i)^week" }, headers: { "x-kyro-week-used-percent": "42", "anthropic-ratelimit-unified-reset": String(reset) }, reply: [{ text: "Used some of the week." }] },
        { name: "job", match: { user: "(?i)^start a job" }, reply: [{ tool: "run_shell_command", args: { command: "ping -n 20 127.0.0.1", is_background: true } }] },
        ...(script.turns ?? []),
      ],
    },
    files,
    git: true,
    prefs: dark,
    settings: { mode: "auto" },
  });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const status = page.getByRole("contentinfo", { name: "Status" });

  await app.sendMessage("week check");
  await app.waitForText("Used some of the week.");
  await idle(app, id);
  const week = status.getByRole("button", { name: /Kyro 42% · resets/ });
  await expect(week).toBeVisible();
  await week.click();
  await expect(page.getByRole("dialog", { name: "Context" })).toContainText(/42%/);
  await escape(page);

  await app.sendMessage("start a job please");
  const jobs = status.getByRole("button", { name: /1 job/ });
  await expect(jobs).toBeVisible({ timeout: 20_000 });
  await shot(app, "chrome-status-chips");
  await jobs.click();
  await expect(page.getByText(/ping -n 20 127\.0\.0\.1/).first()).toBeVisible();
  await escape(page);
  await idle(app, id, 40_000).catch(() => undefined);

  // Bypass: each call Auto would have asked about (a delete) runs unasked and counts.
  await app.composer().focus();
  await page.keyboard.press("Shift+Tab");
  await expect.poll(() => control(app, id, "mode")).toBe("bypass");
  await app.sendMessage("delete the notes");
  await expect(status).toContainText("1 unasked");
});
