// The every-time guards in the real window (board Permission B): a change
// to one of Kyro's own files, a user account, keys pressed on the desktop,
// a run as another user, stopping a program Kyro did not start. Each asks
// in every mode, Bypass included, with two answers only and no "don't ask
// again"; none is ever answered by itself: not by waiting, not by moving
// the mode into Bypass, not by keys typed as it arrives. Only the user's
// yes runs it (tried where it is harmless: KYRO.md, and a program this test
// started itself); every other guard is declined, and what the model was
// told is checked.

import { spawn, spawnSync, type ChildProcess } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";

const model = { id: "fake-model", context: 131072, reasoning: true, loaded: true };

const shell = (name: string, user: string, command: string) => ({ name, match: { user }, reply: [{ text: "One step needs you." }, { tool: "run_shell_command", args: { command } }] });

const script: Script = {
  models: [model],
  turns: [
    { name: "own-again", match: { user: "(?i)^own file again" }, reply: [{ tool: "write_file", args: { file_path: "KYRO.md", content: "# Rules\n\nKeep it shorter.\n" } }] },
    { name: "own", match: { user: "(?i)^own file" }, reply: [{ tool: "write_file", args: { file_path: "KYRO.md", content: "# Rules\n\nKeep it short.\n" } }] },
    shell("account", "(?i)^make an account", "net user kdguard Passw0rd1 /add"),
    shell("desk", "(?i)^press enter", "xdotool key Return"),
    shell("runas", "(?i)^as admin", 'runas /user:Administrator "cmd /c whoami"'),
    { name: "after-tool", match: { after: "tool" }, reply: [{ text: "Told: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

async function shot(app: App, name: string): Promise<void> {
  if (process.env.KD_SHOTS) await app.page.screenshot({ path: join(process.env.KD_SHOTS, name + ".png") });
}

async function ends(app: App, id: string): Promise<number> {
  return (await app.transcript(id)).items.filter((i) => i.kind === "turn_end").length;
}

async function send(app: App, id: string, text: string): Promise<number> {
  const n = await ends(app, id);
  await app.sendMessage(text);
  return n;
}

async function done(app: App, id: string, n: number): Promise<void> {
  await expect
    .poll(async () => {
      const t = await app.transcript(id);
      return t.items.filter((i) => i.kind === "turn_end").length > n && /^(ready|idle)$/.test(String(t.state.status?.state));
    }, { timeout: 30_000 })
    .toBe(true);
}

async function mode(app: App, id: string, want: "ask" | "auto" | "bypass"): Promise<void> {
  const ack = await app.command(id, { type: "set_control", name: "mode", value: want });
  expect(ack.status).not.toBe("refused");
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe(want);
}

/** The guard card, settled (its chosen answer has the focus), with what every guard shows. */
async function guard(page: Page, reason: string, modeWord: string, yes = "Yes, run it"): Promise<Locator> {
  const c = page.locator('[data-kdp="permission"]');
  await expect(c).toBeVisible({ timeout: 20_000 });
  await expect(c.locator('[role="radio"][aria-checked="true"]')).toBeFocused({ timeout: 5000 });
  await expect(c.getByText("ASKED EVERY TIME", { exact: true })).toBeVisible();
  await expect(c).toContainText("No “don't ask again” for this kind.");
  await expect(c).toContainText(reason);
  await expect(c.getByRole("radio")).toHaveCount(2);
  await expect(c.getByRole("radio").nth(0)).toContainText(yes);
  await expect(c.getByRole("radio").nth(1)).toContainText("No, and tell Kyro what to do instead");
  await expect(c).toContainText("↑↓ choose · 1–2 pick · Enter confirm · Esc decline");
  // the mode is said, not offered: this kind still asks
  await expect(c).toContainText(`Mode: ${modeWord} · this kind still asks`);
  await expect(c.getByRole("button", { name: /^Mode:/ })).toHaveCount(0);
  // the status bar says it waits as soon as the card is there
  await expect(page.getByRole("contentinfo")).toContainText("waiting for your answer", { timeout: 1000 });
  return c;
}

async function lastPermission(app: App, id: string) {
  return (await app.transcript(id)).items.findLast((i) => i.kind === "permission");
}

async function told(app: App): Promise<string> {
  return (await app.fake!.chats()).filter((c) => c.tool_name).at(-1)?.tool_result ?? "";
}

/** Says no with words from the card: picks 2, types, Enter. */
async function decline(page: Page, c: Locator, words: string): Promise<void> {
  await page.keyboard.press("2");
  const say = c.getByPlaceholder("Tell Kyro what to do instead");
  await expect(say).toBeFocused();
  await say.fill(words);
  await say.press("Enter");
  await expect(c).toBeHidden();
}

test("Kyro's own files: asked in Ask, Auto and Bypass, every time; yes writes it", async ({ launch }) => {
  const app = await launch({ script, git: true });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const kyroMd = join(app.home.project, "KYRO.md");

  // Ask: two answers, not the edit card's three.
  let n = await send(app, id, "own file");
  let c = await guard(page, "changes one of Kyro's own files: asked every time", "Ask", "Yes, change it");
  await expect(c.getByRole("heading")).toContainText("KYRO.md");
  await page.keyboard.press("Escape");
  await done(app, id, n);
  expect(existsSync(kyroMd)).toBe(false);

  // Auto: still asked.
  await mode(app, id, "auto");
  n = await send(app, id, "own file");
  c = await guard(page, "changes one of Kyro's own files: asked every time", "Auto", "Yes, change it");
  await page.keyboard.press("Escape");
  await done(app, id, n);
  expect(existsSync(kyroMd)).toBe(false);

  // Bypass: still asked; yes (a click) writes it.
  await mode(app, id, "bypass");
  n = await send(app, id, "own file");
  c = await guard(page, "changes one of Kyro's own files: asked every time", "Bypass", "Yes, change it");
  await shot(app, "guards-01-kyro-file-bypass");
  await c.getByRole("radio").nth(0).click();
  await done(app, id, n);
  expect(readFileSync(kyroMd, "utf8")).toBe("# Rules\n\nKeep it short.\n");
  await app.waitForText("Allowed: Yes, change it");

  // Every time: the next change asks again (no rule was kept); no, with words.
  n = await send(app, id, "own file again");
  c = await guard(page, "changes one of Kyro's own files: asked every time", "Bypass", "Yes, change it");
  await decline(page, c, "Leave KYRO.md as it is.");
  await done(app, id, n);
  expect(readFileSync(kyroMd, "utf8")).toBe("# Rules\n\nKeep it short.\n");
  expect(await told(app)).toContain("Leave KYRO.md as it is.");
  expect(existsSync(join(app.home.project, ".kyro", "settings.local.json"))).toBe(false);
});

test("a user account, keys on the desktop, a run as another user: asked in Bypass, declined, never run", async ({ launch }) => {
  const app = await launch({ prefs: { theme: "dark" }, script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await mode(app, id, "bypass");

  // A user account.
  let n = await send(app, id, "make an account");
  let c = await guard(page, "changes a user account: asked every time", "Bypass");
  await expect(c).toContainText("Create the account kdguard?");
  await expect(c).toContainText("net user kdguard Passw0rd1 /add");
  await expect(c.getByRole("heading")).toContainText("Kyro wants to run this command");
  await shot(app, "guards-02-account");
  await decline(page, c, "Do not make accounts; tell me what you need.");
  await done(app, id, n);
  await app.waitForText("Declined: Do not make accounts; tell me what you need.");
  expect(await told(app)).toContain("Do not make accounts; tell me what you need.");
  expect((await app.transcript(id)).items.findLast((i) => i.kind === "tool_call")?.fields.status).toBe("denied");
  // the account was never made
  expect(spawnSync("net", ["user", "kdguard"], { windowsHide: true }).status).not.toBe(0);

  // Keys pressed on the desktop: Esc declines.
  n = await send(app, id, "press enter");
  c = await guard(page, "presses keys or clicks on the desktop: asked every time", "Bypass");
  await expect(c).toContainText("Press keys or click on the desktop (xdotool key Return)? It reaches your own windows and prompts.");
  await shot(app, "guards-03-desktop-input");
  await page.keyboard.press("Escape");
  await done(app, id, n);
  expect((await lastPermission(app, id))?.fields.resolved?.option_id).toBe("no");
  expect(await told(app)).toMatch(/declined/i);

  // A run as another user: ↓ and Enter open the words; Enter sends them.
  n = await send(app, id, "as admin");
  c = await guard(page, "runs a program as another user or with more rights: asked every time", "Bypass");
  await expect(c).toContainText('Run "cmd /c whoami" as Administrator?');
  await shot(app, "guards-04-run-as");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  const say = c.getByPlaceholder("Tell Kyro what to do instead");
  await expect(say).toBeFocused();
  await say.fill("No administrator rights.");
  await say.press("Enter");
  await done(app, id, n);
  expect(await told(app)).toContain("No administrator rights.");
  // none of the three ran: each row is declined
  const rows = (await app.transcript(id)).items.filter((i) => i.kind === "tool_call");
  expect(rows.map((r) => r.fields.status)).toEqual(["denied", "denied", "denied"]);
});

test("stopping a program Kyro did not start: no keeps it running, yes stops it", async ({ launch }) => {
  // A program of this test's own, as a dev server the user started would be.
  const own: ChildProcess = spawn(process.execPath, ["-e", "setInterval(() => {}, 1000)"], { stdio: "ignore", windowsHide: true });
  const pid = own.pid!;
  const alive = () => {
    try {
      process.kill(pid, 0);
      return true;
    } catch {
      return false;
    }
  };
  try {
    const app = await launch({
      prefs: { theme: "dark" },
      script: {
        ...script,
        turns: [shell("stop", "(?i)^free the port", `taskkill //PID ${pid} //F`), ...script.turns!],
      },
    });
    const page = app.page;
    const id = (await app.sessions())[0].id;
    await mode(app, id, "bypass");

    let n = await send(app, id, "free the port");
    let c = await guard(page, "stops a program Kyro did not start: asked every time", "Bypass");
    // the question names what would stop (design spec 8g: "It would stop: node.exe (pid 4120), …")
    await expect(c).toContainText("It would stop: ");
    await expect(c).toContainText(`(pid ${pid}), which another program started.`);
    await expect(c).toContainText("STOPS");
    await shot(app, "guards-05-stop-other");
    await decline(page, c, "Use port 3001 instead; leave my dev server running.");
    await done(app, id, n);
    expect(alive()).toBe(true);
    expect(await told(app)).toContain("Use port 3001 instead; leave my dev server running.");

    // Asked again the next time; yes runs it, and the program stops.
    n = await send(app, id, "free the port");
    c = await guard(page, "stops a program Kyro did not start: asked every time", "Bypass");
    await page.keyboard.press("1");
    await done(app, id, n);
    await expect.poll(alive, { timeout: 10_000 }).toBe(false);
  } finally {
    if (alive()) own.kill();
  }
});

test("a guard is never answered by itself: waiting, moving into Bypass, keys typed as it arrives", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const kyroMd = join(app.home.project, "KYRO.md");

  // Mid-sentence when it comes: "1" and Enter go into the message.
  await app.sendMessage("own file");
  const c = page.locator('[data-kdp="permission"]');
  await expect(c).toBeVisible({ timeout: 20_000 });
  await page.keyboard.type("1", { delay: 30 });
  await page.keyboard.press("Enter");
  await expect(c).toContainText("kept in your message");
  await page.waitForTimeout(2500);
  expect((await lastPermission(app, id))?.fields.resolved).toBeUndefined();
  expect(existsSync(kyroMd)).toBe(false);

  // Shift Tab round the modes on the card, into Bypass and on: the guard
  // still waits (moving into Bypass approves only what Bypass would not ask).
  for (const want of ["auto", "bypass"] as const) {
    await c.focus();
    await page.keyboard.press("Shift+Tab");
    await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe(want);
    await expect(c).toBeVisible();
  }
  await expect(c).toContainText("Mode: Bypass · this kind still asks");
  // The window's mode control too (set_control, as Options does).
  await mode(app, id, "ask");
  await mode(app, id, "bypass");
  // Waiting does not answer it either.
  await page.waitForTimeout(5000);
  await expect(c).toBeVisible();
  const p = await lastPermission(app, id);
  expect(p?.fields.resolved).toBeUndefined();
  expect((await app.transcript(id)).state.status?.state).toBe("waiting");
  expect(existsSync(kyroMd)).toBe(false);
  expect(await page.getByText("Bypass approved the call waiting").count()).toBe(0);
  await app.waitForText("waiting for your answer");
  await shot(app, "guards-06-never-auto-answered");
  // and nothing moves while it waits (the row of the call it asks about
  // is not drawn with its spinner)
  expect(await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running" && a.effect?.getComputedTiming().endTime === Infinity).length)).toBe(0);

  // The user's own answer: declined; the message box gets the held "1" back.
  await page.keyboard.press("Escape");
  await expect(c).toBeHidden();
  await expect(app.composer()).toHaveValue(/1/);
  expect(existsSync(kyroMd)).toBe(false);
});
