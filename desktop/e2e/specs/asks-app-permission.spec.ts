// Permission cards in the real window (boards Permission A, ComposerStates'
// held typing): Ask mode's three answers (once, always, no with what to do
// instead) and Esc; the keys and the clicks; typing kept in the message
// while a card arrives; Auto asking before a delete only; Bypass running it
// unasked; the card's own mode control, and moving into Bypass approving the
// call that waits. Each answer is checked where it lands: the file on disk,
// the rule saved, what the model was told.

import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";

const model = { id: "fake-model", context: 131072, reasoning: true, loaded: true };

/** "write NAME" writes NAME.txt; "delete NAME" removes NAME.txt with a shell command. */
function writes(...names: string[]): Script["turns"] {
  return names.flatMap((n) => [
    { name: "write-" + n, match: { user: `(?i)^write ${n}$` }, reply: [{ text: `Writing ${n}.txt.` }, { tool: "write_file", args: { file_path: `${n}.txt`, content: `${n} from the fake model\n` } }] },
    { name: "delete-" + n, match: { user: `(?i)^delete ${n}$` }, reply: [{ tool: "run_shell_command", args: { command: `rm ${n}.txt` } }] },
  ]);
}

const script: Script = {
  models: [model],
  turns: [
    ...writes("one", "two", "three", "four", "five", "six", "seven", "eight", "notes", "old", "nine", "ten"),
    { name: "long", match: { user: "(?i)^write long$" }, reply: [{ tool: "write_file", args: { file_path: "long.txt", content: Array.from({ length: 40 }, (_, i) => `line ${i + 1}`).join("\n") + "\n" } }] },
    { name: "helper", match: { user: "(?i)^use a helper" }, reply: [{ tool: "agent", args: { role: "explorer", task: "Push the branch to origin and report.", title: "Push it" } }] },
    { name: "sub-push", match: { user: "Push the branch to origin and report" }, reply: [{ tool: "run_shell_command", args: { command: "git push origin main" } }] },
    { name: "after-tool", match: { after: "tool" }, reply: [{ text: "Told: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

async function shot(app: App, name: string): Promise<void> {
  if (process.env.KD_SHOTS) await app.page.screenshot({ path: join(process.env.KD_SHOTS, name + ".png") });
}

/** How many turns of a session have ended. */
async function ends(app: App, id: string): Promise<number> {
  return (await app.transcript(id)).items.filter((i) => i.kind === "turn_end").length;
}

/** Sends a message from the message box; returns the turns ended before it. */
async function send(app: App, id: string, text: string): Promise<number> {
  const n = await ends(app, id);
  await app.sendMessage(text);
  return n;
}

/** Waits until a turn after the n-th has ended and the session is idle. */
async function done(app: App, id: string, n: number): Promise<void> {
  await expect
    .poll(async () => {
      const t = await app.transcript(id);
      return t.items.filter((i) => i.kind === "turn_end").length > n && /^(ready|idle)$/.test(String(t.state.status?.state));
    }, { timeout: 30_000 })
    .toBe(true);
}

/** The docked permission card. */
function card(page: Page): Locator {
  return page.locator('[data-kdp="permission"]');
}

/** Waits for the card and past the moment it holds keys and clicks. */
async function cardShown(page: Page, title: string | RegExp): Promise<Locator> {
  const c = card(page);
  await expect(c).toBeVisible({ timeout: 20_000 });
  await expect(c.getByRole("heading")).toContainText(title);
  // the card takes the keys once it settles and the typing that sent the
  // message is 1.5 s old: its chosen answer gets the focus
  await expect(c.locator('[role="radio"][aria-checked="true"]')).toBeFocused({ timeout: 5000 });
  return c;
}

/** What the model was told for its last call of a tool. */
async function told(app: App, tool: string): Promise<string> {
  const r = (await app.fake!.chats()).filter((c) => c.tool_name === tool).at(-1);
  return r?.tool_result ?? "";
}

/** The newest prompt item of a session and how it was answered. */
async function lastPrompt(app: App, id: string) {
  return (await app.transcript(id)).items.findLast((i) => i.kind === "permission");
}

test("Ask: once, don't ask again, no with what to do instead, and Esc", async ({ launch }) => {
  const app = await launch({ prefs: { theme: "dark" }, script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  let n = 0;
  const project = app.home.project;

  // Once: the number key, after the card settles.
  n = await send(app, id, "write one");
  let c = await cardShown(page, "Kyro wants to create");
  await expect(c.getByRole("heading")).toContainText("one.txt");
  await expect(c.getByRole("heading")).toContainText("1 line");
  await expect(c).toContainText("Why it asks");
  await expect(c).toContainText("edits files");
  await expect(c).toContainText("project files can be restored with Undo");
  await expect(c.getByRole("radio")).toHaveCount(3);
  await expect(c.getByRole("radio").nth(0)).toContainText("Yes, change it");
  await expect(c.getByRole("radio").nth(1)).toContainText("don't ask again");
  await expect(c.getByRole("radio").nth(2)).toContainText("No, and tell Kyro what to do instead");
  await expect(c.getByRole("radio").nth(0)).toHaveAttribute("aria-checked", "true");
  await expect(c).toContainText("↑↓ choose · 1–3 pick · Enter confirm · Esc decline");
  await expect(c.getByRole("button", { name: /^Mode: Ask/ })).toBeVisible();
  // the composer gives the card its place, and the status says it waits
  await expect(app.composer()).toBeHidden();
  await app.waitForText("waiting for your answer");
  await shot(app, "permission-01-ask-card");
  expect(existsSync(join(project, "one.txt"))).toBe(false);
  await page.keyboard.press("1");
  await expect(card(page)).toBeHidden();
  await app.waitForText("Allowed: Yes, change it");
  await done(app, id, n);
  expect(readFileSync(join(project, "one.txt"), "utf8")).toBe("one from the fake model\n");
  expect((await lastPrompt(app, id))?.fields.resolved?.option_id).toBe("once");
  await expect(app.composer()).toBeVisible();

  // Once asks again next time: the keys ↓ ↑ and Enter.
  n = await send(app, id, "write two");
  c = await cardShown(page, "two.txt");
  await page.keyboard.press("ArrowDown");
  await expect(c.getByRole("radio").nth(1)).toHaveAttribute("aria-checked", "true");
  await page.keyboard.press("ArrowUp");
  await expect(c.getByRole("radio").nth(0)).toHaveAttribute("aria-checked", "true");
  await page.keyboard.press("Enter");
  await app.waitForText("Told: Created two.txt");
  await done(app, id, n);
  expect(existsSync(join(project, "two.txt"))).toBe(true);

  // No, and what to do instead: the field opens; Esc goes back to the
  // choices; Enter sends; nothing is written and the model gets the words.
  n = await send(app, id, "write three");
  c = await cardShown(page, "three.txt");
  await c.getByRole("radio").nth(2).click();
  const say = c.getByPlaceholder("Tell Kyro what to do instead");
  await expect(say).toBeFocused();
  await expect(c).toContainText("Enter sends · Esc back");
  await page.keyboard.press("Escape");
  await expect(say).toBeHidden();
  await expect(card(page)).toBeVisible();
  await page.keyboard.press("3");
  await expect(say).toBeFocused();
  await say.fill("Name it third.txt instead.");
  await shot(app, "permission-02-no-with-words");
  await say.press("Enter");
  await app.waitForText("Declined: Name it third.txt instead.");
  await done(app, id, n);
  expect(existsSync(join(project, "three.txt"))).toBe(false);
  expect(await told(app, "write_file")).toContain("Name it third.txt instead.");
  const denied = (await app.transcript(id)).items.findLast((i) => i.kind === "tool_call");
  expect(denied?.fields.status).toBe("denied");

  // Esc declines without words.
  n = await send(app, id, "write four");
  c = await cardShown(page, "four.txt");
  await page.keyboard.press("Escape");
  await expect(card(page)).toBeHidden();
  await done(app, id, n);
  expect(existsSync(join(project, "four.txt"))).toBe(false);
  // Esc is "no" without words, as the terminal's Esc
  const esc = (await lastPrompt(app, id))?.fields.resolved;
  expect(esc?.option_id).toBe("no");
  expect(esc?.text).toBeUndefined();
  expect(await told(app, "write_file")).toMatch(/declined|not allowed|denied/i);

  // Don't ask again (a click): written, the rule saved in the project, and
  // the next edit runs without a card.
  n = await send(app, id, "write five");
  c = await cardShown(page, "five.txt");
  await c.getByRole("radio").nth(1).click();
  await app.waitForText(/Allowed: Yes, and don.t ask again/);
  await done(app, id, n);
  expect(existsSync(join(project, "five.txt"))).toBe(true);
  const local = JSON.parse(readFileSync(join(project, ".kyro", "settings.local.json"), "utf8"));
  expect(JSON.stringify(local.permissions?.allow ?? [])).toMatch(/write_file|edit/i);
  const asked = (await app.transcript(id)).items.filter((i) => i.kind === "permission").length;
  n = await send(app, id, "write six");
  await app.waitForText("Told: Created six.txt");
  await done(app, id, n);
  expect(existsSync(join(project, "six.txt"))).toBe(true);
  expect((await app.transcript(id)).items.filter((i) => i.kind === "permission").length).toBe(asked);
  await shot(app, "permission-03-answered-lines");
});

test("a card holds the keys typed as it arrives, and gives them back to the message", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  let n = 0;

  // Mid-sentence when the card comes: the keys (digits and Enter too) go
  // into the message, never into the card.
  n = await send(app, id, "write seven");
  await expect(card(page)).toBeVisible({ timeout: 20_000 });
  await page.keyboard.type(" and keep 2 names", { delay: 40 });
  await page.keyboard.press("Enter");
  await expect(card(page)).toContainText("kept in your message");
  await expect(card(page)).toContainText("and keep 2 names");
  await shot(app, "permission-04-held-typing");
  // the card took nothing
  expect((await lastPrompt(app, id))?.fields.resolved).toBeUndefined();
  expect(existsSync(join(app.home.project, "seven.txt"))).toBe(false);
  // once the typing stops the card takes the keys: its chosen answer has the focus
  await expect(card(page).getByRole("radio").nth(0)).toBeFocused({ timeout: 5000 });
  await page.keyboard.press("1");
  await done(app, id, n);
  expect(existsSync(join(app.home.project, "seven.txt"))).toBe(true);
  // the words come back to the message box
  await expect(app.composer()).toBeVisible();
  await expect(app.composer()).toHaveValue(/and keep 2 names/);
});

test("Auto asks before deleting only; Bypass runs it unasked; the card's mode control", async ({ launch }) => {
  const app = await launch({ script, files: { "notes.txt": "notes\n", "old.txt": "old\n", "nine.txt": "nine\n" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  let n = 0;
  const project = app.home.project;

  // Shift Tab in the message box: Ask → Auto.
  await app.composer().focus();
  await page.keyboard.press("Shift+Tab");
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("auto");
  await expect(page.getByText("Auto: free hand in the project").first()).toBeVisible();
  await shot(app, "permission-05-auto-notice");

  // An edit runs without asking in Auto.
  n = await send(app, id, "write eight");
  await app.waitForText("Told: Created eight.txt");
  await done(app, id, n);
  expect(existsSync(join(project, "eight.txt"))).toBe(true);
  expect((await app.transcript(id)).items.some((i) => i.kind === "permission")).toBe(false);

  // A delete asks, with its danger chip.
  n = await send(app, id, "delete notes");
  const c = await cardShown(page, "Kyro wants to run this command");
  await expect(c).toContainText("rm notes.txt");
  await expect(c).toContainText("DELETES");
  await expect(c).toContainText("deletes files");
  await expect(c.getByRole("button", { name: /^Mode: Auto/ })).toBeVisible();
  await shot(app, "permission-06-auto-delete");
  await c.getByRole("radio").nth(0).click();
  await done(app, id, n);
  expect(existsSync(join(project, "notes.txt"))).toBe(false);

  // The card's mode control moves the mode on (Auto → Bypass): Bypass would
  // not ask, so the call waiting is approved and a quiet line says so.
  n = await send(app, id, "delete nine");
  const c2 = await cardShown(page, "Kyro wants to run this command");
  await c2.getByRole("button", { name: /^Mode: Auto/ }).click();
  await app.waitForText("Bypass approved the call waiting");
  await done(app, id, n);
  expect((await app.transcript(id)).state.status?.mode).toBe("bypass");
  expect(existsSync(join(project, "nine.txt"))).toBe(false);
  await expect(page.getByText("Bypass on").first()).toBeVisible();

  // Bypass: the delete runs unasked, its row flagged, the status bar counts it.
  const before = (await app.transcript(id)).items.filter((i) => i.kind === "permission").length;
  n = await send(app, id, "delete old");
  await done(app, id, n);
  expect(existsSync(join(project, "old.txt"))).toBe(false);
  const items = (await app.transcript(id)).items;
  expect(items.filter((i) => i.kind === "permission").length).toBe(before);
  expect(items.findLast((i) => i.kind === "tool_call")?.fields.unasked).toBe(true);
  await expect(page.getByText("UNASKED").first()).toBeVisible();
  await expect(page.getByText(/\d+ unasked/).first()).toBeVisible();
  await shot(app, "permission-07-bypass-unasked");

  // Shift Tab again: Bypass → Ask; an edit asks once more.
  await app.composer().focus();
  await page.keyboard.press("Shift+Tab");
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("ask");
  n = await send(app, id, "write ten");
  const c3 = await cardShown(page, "ten.txt");
  // Shift Tab on the card: Ask → Auto approves nothing (only Bypass does).
  await page.keyboard.press("Shift+Tab");
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("auto");
  await expect(c3).toBeVisible();
  expect(existsSync(join(project, "ten.txt"))).toBe(false);
  await page.keyboard.press("Escape");
  await done(app, id, n);
  expect(existsSync(join(project, "ten.txt"))).toBe(false);
});

test("a long change: the preview cut to its first rows, Show all lines and Ctrl O", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  let n = 0;
  n = await send(app, id, "write long");
  const c = await cardShown(page, "long.txt");
  await expect(c.getByRole("heading")).toContainText("40 lines");
  const all = c.getByRole("button", { name: /Show all lines/ });
  await expect(all).toBeVisible();
  await expect(c).not.toContainText("line 30");
  await all.click();
  // every line, paged in place twelve rows at a time (8g): the answers stay
  // in view; PgDn and PgUp move the page
  await expect(c).toContainText("lines 1–12 of 40");
  await expect(c.getByRole("button", { name: /Show fewer/ })).toBeVisible();
  await expect(c.getByRole("radio").nth(2)).toBeInViewport();
  await page.keyboard.press("PageDown");
  await expect(c).toContainText("lines 13–24 of 40");
  await page.keyboard.press("PageDown");
  await expect(c).toContainText("lines 25–36 of 40");
  await expect(c).toContainText("line 30");
  await shot(app, "permission-08-show-all-lines");
  await page.keyboard.press("PageUp");
  await expect(c).toContainText("lines 13–24 of 40");
  await c.getByRole("radio").nth(0).focus();
  await page.keyboard.press("Control+o");
  await expect(c).not.toContainText("line 30");
  await expect(c).not.toContainText(/lines \d+–\d+ of 40/);
  await expect(c.getByRole("button", { name: /Show all lines/ })).toBeVisible();
  await page.keyboard.press("1");
  await done(app, id, n);
  expect(readFileSync(join(app.home.project, "long.txt"), "utf8").split("\n").length).toBe(41);
});

test("a subagent's card says whose it is; a card answered elsewhere goes; /mode's list", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  let n = 0;

  // An agent asks: the card names it; no, with words, reaches that agent
  // (its model), not the main one.
  n = await send(app, id, "use a helper");
  const c = await cardShown(page, "Kyro wants to run this command");
  await expect(c).toContainText("for the explorer");
  // the tag names which agent it is (Permission board: "for the builder · agent 4")
  await expect(c.getByText(/^for the explorer · agent \d+$/)).toBeVisible();
  await expect(c).toContainText("git push origin main");
  await expect(c).toContainText("sends something off this machine");
  // the right panel's RUNNING has the agent, waiting for the user
  const running = page.getByRole("complementary").getByRole("region", { name: "Running" });
  await expect(running).toContainText("explorer");
  await expect(running).toContainText("waiting for your permission");
  await shot(app, "permission-09-subagent-card");
  await page.keyboard.press("3");
  await c.getByPlaceholder("Tell Kyro what to do instead").fill("Do not push; report what would go.");
  await page.keyboard.press("Enter");
  await done(app, id, n);
  const pushed = (await app.fake!.chats()).find((r) => r.tool_name === "run_shell_command");
  expect(pushed?.tool_result).toContain("Do not push; report what would go.");
  expect(pushed?.user).toContain("Push the branch to origin and report");

  // Answered from elsewhere (another window, the console's page): the
  // docked card goes and the line says how it was answered.
  n = await send(app, id, "write nine");
  await cardShown(page, "nine.txt");
  const p = (await app.transcript(id)).items.findLast((i) => i.kind === "permission" && !i.fields.resolved)!;
  const ack = await app.command(id, { type: "answer", request_id: p.id, option_id: "no", text: "Not now." });
  expect(ack.status).not.toBe("refused");
  await expect(card(page)).toBeHidden();
  await app.waitForText("Declined: Not now.");
  await done(app, id, n);
  expect(existsSync(join(app.home.project, "nine.txt"))).toBe(false);
  await expect(app.composer()).toBeVisible();

  // /mode with no word opens Options at its Permission mode: Auto from there.
  await app.sendMessage("/mode");
  const options = page.getByRole("dialog", { name: "Options for this session" });
  await expect(options).toBeVisible({ timeout: 15_000 });
  const modes = options.getByRole("radiogroup", { name: "Permission mode" });
  await expect(modes.getByRole("radio", { name: "Ask" })).toBeChecked();
  await shot(app, "permission-10-mode-options");
  await modes.getByRole("radio", { name: "Auto" }).click();
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("auto");
  await expect(modes.getByRole("radio", { name: "Auto" })).toBeChecked();
  await page.keyboard.press("Escape");
  await expect(options).toBeHidden();
});

test("a card brings the conversation back from the work view, closes a popover, and the title says Needs you", async ({ launch }) => {
  const app = await launch({
    script: {
      ...script,
      turns: [
        { name: "slow", match: { user: "(?i)^slowly write" }, reply: [{ wait_ms: 1500 }, { tool: "write_file", args: { file_path: "slow.txt", content: "slow\n" } }] },
        ...script.turns!,
      ],
    },
  });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const banner = page.getByRole("banner");

  // The work view is open when the card comes: the conversation comes back.
  let n = await send(app, id, "slowly write a");
  await page.keyboard.press("Control+e");
  await expect(page.getByRole("log", { name: "Conversation" })).toBeHidden();
  const c = await cardShown(page, "slow.txt");
  await expect(page.getByRole("log", { name: "Conversation" })).toBeVisible();
  await expect(banner).toContainText("Needs you");
  await page.keyboard.press("Escape");
  await done(app, id, n);
  await expect(banner).not.toContainText("Needs you");

  // Options is open when the card comes: it closes.
  n = await send(app, id, "slowly write b");
  await page.locator("[data-testid=composer]").getByRole("button", { name: /^Options for this session/ }).click();
  const options = page.getByRole("dialog", { name: "Options for this session" });
  await expect(options).toBeVisible();
  await expect(c).toBeVisible({ timeout: 20_000 });
  await expect(options).toBeHidden();
  await expect(c.locator('[role="radio"][aria-checked="true"]')).toBeFocused({ timeout: 5000 });
  await page.keyboard.press("1");
  await done(app, id, n);
  expect(readFileSync(join(app.home.project, "slow.txt"), "utf8")).toBe("slow\n");
});
