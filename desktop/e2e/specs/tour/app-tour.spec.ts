// The boards' main paths in the real window, as the user takes them: the
// keys, the buttons and what is on screen, never the frontend's insides.
// Each test is one board (or two that share a session); a failure keeps
// its screenshot. KD_SHOTS=<folder> also saves a screenshot of each screen.

import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { test, expect, type App } from "../../lib/fixtures.ts";
import type { Script } from "../../lib/fake.ts";

const model = { id: "fake-model", context: 131072, reasoning: true, loaded: true };

const script: Script = {
  models: [model],
  turns: [
    { name: "write", match: { user: "(?i)^write" }, reply: [{ reasoning: "I will write hello.txt." }, { text: "Writing it." }, { tool: "write_file", args: { file_path: "hello.txt", content: "Hello from the fake model.\n" } }] },
    { name: "own", match: { user: "(?i)^own file" }, reply: [{ tool: "write_file", args: { file_path: "KYRO.md", content: "# Rules\n" } }] },
    { name: "ask", match: { user: "(?i)^ask me" }, reply: [{ tool: "ask_user", args: { question: "Which colour should the button be?", header: "Colour", options: [{ label: "Red", description: "Loud" }, { label: "Blue", description: "Calm", recommended: true }] } }] },
    { name: "refuse", match: { user: "(?i)^refuse" }, finish: "refusal", reply: [{ text: "I can't help with that." }] },
    { name: "long", match: { user: "(?i)^long" }, tps: 200, reply: [{ long: 1600 }] },
    { name: "after-tool", match: { after: "tool" }, reply: [{ text: "Done: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

async function shot(app: App, name: string): Promise<void> {
  if (process.env.KD_SHOTS) await app.page.screenshot({ path: join(process.env.KD_SHOTS, name + ".png") });
}

/** Waits until the session is idle (no turn, no card). */
async function idle(app: App, id: string): Promise<void> {
  await expect.poll(async () => String((await app.transcript(id)).state.status?.state), { timeout: 30_000 }).toMatch(/^(ready|idle)$/);
}

/** Picks a docked card's option by its number, past the card's held-typing moment. */
async function pick(page: Page, n: number): Promise<void> {
  const option = page.getByRole("radio").filter({ hasText: new RegExp(`^\\s*${n}\\s`) }).first();
  await option.waitFor({ timeout: 20_000 });
  await page.waitForTimeout(700);
  await option.click();
}

test("main: the welcome, a permission card, the turn's proof, the views and the popovers", async ({ launch }) => {
  const app = await launch({ script, git: true, files: { "README.md": "# Demo\n" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  // An empty session opens on the welcome.
  await app.waitForText("Ready when you are");
  await shot(app, "01-welcome");

  // Ask mode: the card, answered from the window; the footer has the proof.
  await app.sendMessage("write a file please");
  await app.waitForText("Kyro wants to create hello.txt");
  await shot(app, "02-permission");
  await pick(page, 1);
  await app.waitForText("Changed 1 file");
  await idle(app, id);
  expect(readFileSync(join(app.home.project, "hello.txt"), "utf8")).toBe("Hello from the fake model.\n");
  // The tile shows once in the turn, though the answered card stands between.
  const turn = page.locator("section.turn").last();
  expect(await turn.locator(".reply .mark svg, .reply .mark img").count()).toBe(1);
  await shot(app, "03-main");

  // The work, changes and sessions views, and back with Esc.
  await page.keyboard.press("Control+e");
  await expect(page.getByText("Stop all").or(page.getByText("Nothing is running")).first()).toBeVisible();
  await page.keyboard.press("Escape");
  await page.keyboard.press("Control+d");
  await expect(page.getByRole("tab", { name: "This turn" })).toBeVisible();
  await app.waitForText("hello.txt");
  await shot(app, "04-changes");
  await page.keyboard.press("Escape");
  await page.keyboard.press("Control+h");
  // The live conversation is listed (its log is still open in the core).
  await app.waitForText("1 session in project");
  await shot(app, "05-sessions");
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");

  // The palette and the composer's three popovers.
  await page.keyboard.press("Control+k");
  await expect(page.getByRole("dialog").getByText("/plan").first()).toBeVisible();
  await shot(app, "06-palette");
  await page.keyboard.press("Escape");
  const box = page.locator("[data-testid=composer]");
  await box.getByRole("button", { name: /^Options for this session/ }).click();
  await app.waitForText(/permission mode/i);
  await page.keyboard.press("Escape");
  await box.getByRole("button", { name: "Attach" }).click();
  await expect(page.getByPlaceholder(/Search project files/)).toBeVisible();
  await page.keyboard.press("Escape");
  await box.getByRole("button", { name: /^Context:/ }).click();
  await expect(page.getByRole("button", { name: /Compact now/ })).toBeVisible();
  await page.keyboard.press("Escape");

  // Settings, and back.
  await page.keyboard.press("Control+,");
  await app.waitForText("Models and servers");
  await shot(app, "07-settings");
  await page.keyboard.press("Escape");
  await expect(app.composer()).toBeVisible();
});

test("asks: a question card, the every-time guard in Bypass, a refusal shown once", async ({ launch }) => {
  const app = await launch({ script, git: true });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  await app.sendMessage("ask me something");
  await app.waitForText("Which colour should the button be?");
  await pick(page, 2);
  await app.waitForText("You answered");
  await idle(app, id);

  // Bypass: Shift Tab twice from Ask.
  await app.composer().focus();
  await page.keyboard.press("Shift+Tab");
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("auto");
  await page.keyboard.press("Shift+Tab");
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("bypass");
  // A change to Kyro's own files still asks, every time, with no "always".
  await app.sendMessage("own file please");
  await app.waitForText("ASKED EVERY TIME");
  await shot(app, "08-guard");
  expect(await page.getByRole("radio").count()).toBe(2);
  // Esc declines (after the moment the card holds typed keys for the message)
  await page.waitForTimeout(1500);
  await page.keyboard.press("Escape");
  await app.waitForText(/Declined|not allowed/);
  await idle(app, id);

  // The engine's notice says the refusal; the reply does not say it again.
  await app.sendMessage("refuse this");
  await app.waitForText("The model declined to answer");
  await idle(app, id);
  const said = (await app.screenText()).split("The model declined").length - 1;
  expect(said).toBe(1);
});

test("streaming: the working strip, a message after the turn shown once, the window idle after", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("long reply please");
  await expect(page.getByRole("button", { name: /^Stop/ }).first()).toBeVisible();
  await app.composer().fill("and one more thing");
  await app.composer().press("Tab");
  await shot(app, "09-streaming");
  await app.waitForText("Fake reply to: and one more thing", 60_000);
  await idle(app, id);
  const log = await page.getByRole("log", { name: "Conversation" }).innerText();
  const shown = log.split("and one more thing").length - 1;
  // once as the message, once in the reply
  expect(shown).toBe(2);
  // Nothing moves while idle.
  await page.waitForTimeout(3000);
  expect(await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running").length)).toBe(0);
});

test("first run: welcome, open a project, trust it, the session opens", async ({ launch }) => {
  const app = await launch({ script, folder: false, trust: false, waitReady: false });
  const page = app.page;
  await app.waitForText("Welcome to Kyro Desktop.");
  await shot(app, "10-first-run");
  await page.getByText("Any server by address").first().click();
  await page.getByRole("button", { name: "Continue" }).click();
  // The folder picker is the system's: the window is given the project instead.
  await page.evaluate((dir) => {
    const f = window.fetch;
    window.fetch = async (u, o) =>
      o && typeof o.body === "string" && o.body.includes("PickFolder") ? new Response(JSON.stringify(dir), { status: 200, headers: { "content-type": "application/json" } }) : f(u, o);
  }, app.home.project);
  await page.getByRole("button", { name: "Open a folder…" }).click();
  // The wizard stays while it opens the session and asks for trust.
  await app.waitForText("Do you trust the files in this folder?");
  // (the title bar says "Set up Kyro Desktop" too while the first run shows)
  await expect(page.getByTestId("first-run").getByText("Set up Kyro Desktop")).toBeVisible();
  await page.getByRole("button", { name: "Yes, trust this folder" }).click();
  await expect(app.composer()).toBeVisible({ timeout: 30_000 });
  await app.waitForText("Ready when you are");
});
