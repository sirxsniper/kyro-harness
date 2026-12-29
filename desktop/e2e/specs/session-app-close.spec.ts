// kd-014, the owner's bug 2 in the real window: a session closed in a
// project came back as "New session · ended" (its core's last frames and
// its end came after the window had taken it off the list), its saved
// conversation was not in the rail, a click showed it with the message box
// off, and Settings could not add a server while it was on screen. Each
// test does what the owner did: a project, a chat, the session closed, a
// new session in the project, a message and its reply.

import { test, expect, type App } from "../lib/fixtures.ts";
import { FakeModel, type Script } from "../lib/fake.ts";
import { until } from "../lib/env.ts";
import { drive, openSettings } from "./settings-lib.ts";
import { card, pick } from "./session-lib.ts";

const script: Script = {
  models: [{ id: "fake-model", context: 131072, loaded: true }],
  turns: [
    // the owner's chat left a server running (python -m http.server): a
    // background job the core stops as it closes, which makes it slow to end
    { name: "serve", match: { user: "(?i)^serve" }, reply: [{ tool: "run_shell_command", args: { command: "ping -n 120 127.0.0.1 > NUL", background: true } }] },
    { name: "after-serve", match: { tool: "run_shell_command" }, reply: [{ text: "Started it." }] },
    { name: "slow", match: { user: "(?i)^slow" }, reply: [{ text: "Slow start." }, { wait_ms: 20000 }, { text: " Slow done." }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

/** The rail's rows, as the user reads them: "serve it · 2m", "New session · ended". */
async function rows(app: App): Promise<string[]> {
  return await app.page.locator(".srow").evaluateAll((els) =>
    els.map((e) => `${e.querySelector(".stitle")?.textContent?.trim()} · ${e.querySelector(".smark")?.textContent?.trim()}`),
  );
}

/** A row by its title. */
function row(app: App, title: string) {
  return app.page.locator(".srow").filter({ has: app.page.locator(".stitle", { hasText: new RegExp(`^${title}$`) }) }).first();
}

/** Sends a message whose reply starts a background job: its card (a job
 * is asked for in every mode) is answered with its first option. */
async function serve(app: App, words: string): Promise<void> {
  await app.sendMessage(words);
  await until("the job card", async () => (await card(app.page).isVisible().catch(() => false)) || (await app.screenText()).includes("Started it."), 30_000, 150);
  if (await card(app.page).isVisible().catch(() => false)) await pick(app.page, 1);
  await app.waitForText("Started it.");
}

/** The number of kd:session events of a kind so far. */
async function count(app: App, what: string): Promise<number> {
  return (await app.events("kd:session")).filter((e) => e.data?.what === what).length;
}

/** "New session here" from the project's ⋯ menu; returns the new session once it is ready. */
async function newSessionHere(app: App): Promise<string> {
  const before = new Set((await app.sessions()).map((s) => s.id));
  await app.page.getByRole("button", { name: /^More for project$/ }).first().click();
  await app.page.getByRole("menuitem", { name: /New session here/ }).click();
  const s = await until("the new session ready", async () => (await app.sessions()).find((x) => !before.has(x.id) && x.state === "ready"), 30_000, 150);
  return s.id;
}

/** Closes the session on screen from its row's ⋯ menu ("Close it" when it works), and waits for its end and its last frames. */
async function closeShown(app: App, working = false): Promise<void> {
  const page = app.page;
  const ended = await count(app, "ended");
  const id = await page.evaluate(() => document.querySelector(".srow.sel .stitle")?.textContent ?? "");
  await page.locator(".srow.sel").getByRole("button", { name: /^More for / }).click();
  await page.getByRole("menuitem", { name: "Close the session" }).click();
  if (working) await page.getByRole("button", { name: "Close it" }).click();
  await until(`"${id}" ended`, async () => (await count(app, "ended")) > ended, 30_000, 100);
  // its bye and its end came; give the rail a moment to draw what follows them
  await page.waitForTimeout(1200);
}

test("a session closed in a project does not come back as New session · ended, and a new session there chats", async ({ launch }) => {
  test.setTimeout(240_000);
  const app = await launch({ script, settings: { mode: "bypass" } });
  const page = app.page;
  page.setDefaultTimeout(15_000);
  const consoleErrors: string[] = [];
  page.on("console", (m) => {
    if (m.type() === "error") consoleErrors.push(m.text());
  });
  await app.waitReady();

  // A chat that leaves a background job running, closed from its row, three times over.
  const titles: string[] = [];
  for (let i = 1; i <= 3; i++) {
    if (i > 1) await newSessionHere(app);
    const words = i === 1 ? "serve it" : `serve it ${i}`;
    titles.push(words);
    await serve(app, words);
    await closeShown(app);
    const now = await rows(app);
    expect(now.filter((r) => r.endsWith(" · ended")), now.join(" | ")).toEqual([]);
    expect(now.some((r) => r.startsWith("New session ·")), now.join(" | ")).toBe(false);
  }
  // And one closed while it works ("Close it").
  await newSessionHere(app);
  await app.sendMessage("slow one");
  await app.waitForText("Slow start.");
  await closeShown(app, true);
  const after = await rows(app);
  expect(after.filter((r) => r.endsWith(" · ended")), after.join(" | ")).toEqual([]);
  // Every closed chat is in the rail as its saved conversation.
  await until("the saved conversations listed", async () => {
    const r = await rows(app);
    return [...titles, "slow one"].every((t) => r.some((x) => x.startsWith(t + " · ")));
  }, 15_000);
  // Each ended as closed, and the window never called the closed one (the 422 on every Close).
  expect((await app.events("kd:session")).filter((e) => e.data?.what === "ended").map((e) => e.data?.info?.why)).toEqual(["closed", "closed", "closed", "closed"]);
  expect(consoleErrors.filter((e) => /422|no session s\d+ is running/.test(e)), consoleErrors.join("\n")).toEqual([]);
  await app.screenshot("close-01-rail-after-closing");

  // The owner's step: New session in the project, a message, its reply.
  await newSessionHere(app);
  await expect(app.composer()).toBeEnabled();
  await app.sendMessage("hello after closing");
  await app.waitForText("Fake reply to: hello after closing");

  // A closed chat's saved row opens it again with what was said, and it chats.
  await row(app, "serve it").locator("button.session").click();
  await app.waitForText("Started it.");
  await expect(app.composer()).toBeEnabled();
  await app.sendMessage("and once more");
  await app.waitForText("Fake reply to: and once more");
  const end = await rows(app);
  expect(end.filter((r) => r.endsWith(" · ended")), end.join(" | ")).toEqual([]);
  await app.screenshot("close-02-reopened-and-chatting");
});

test("a session ended while idle opens again with its conversation on its row's click, and chats", async ({ launch }) => {
  test.setTimeout(300_000);
  const app = await launch({ script, prefs: { idleSessionMinutes: 1 } });
  const page = app.page;
  page.setDefaultTimeout(15_000);
  const first = await app.waitReady();
  await app.sendMessage("remember the word marigold");
  await app.waitForText("Fake reply to: remember the word marigold");
  // A session that never gets a message, then another one, which is shown:
  // the first two are not looked at any more.
  const empty = await newSessionHere(app);
  const shown = await newSessionHere(app);
  await page.locator("body").click({ position: { x: 700, y: 400 } }).catch(() => undefined);
  await app.call("Focus", shown, true);
  await until("the unseen idle sessions ended", async () => !(await app.sessions()).some((s) => s.id === first || s.id === empty), 180_000, 1000);
  for (const id of [first, empty]) {
    const ended = await app.waitForEvent("kd:session", (d) => d.what === "ended" && d.session === id);
    expect(ended.data.info.why).toBe("idle");
  }
  await expect(row(app, "remember the word marigold").locator(".smark")).toHaveText("ended");
  await app.screenshot("close-03-idle-ended-row");

  // Its row's click opens it again (ARCHITECTURE 2: "reopened on a click"): what was said, the box on, a reply.
  await row(app, "remember the word marigold").locator("button.session").click();
  await app.waitForText("Fake reply to: remember the word marigold");
  await expect(app.composer()).toBeEnabled();
  await app.sendMessage("still there after idle");
  await app.waitForText("Fake reply to: still there after idle");
  await app.screenshot("close-04-idle-reopened");

  // The one that ended before its first message: its conversation has no
  // turn, which --resume cannot find (the core ended with exit status 1 and
  // one more ended row came). It opens as a new conversation, and chats.
  const before = new Set((await app.sessions()).map((s) => s.id));
  await page.locator(".srow").filter({ has: page.locator(".smark", { hasText: /^ended$/ }) }).first().locator("button.session").click();
  const again = await until("the empty one open again", async () => (await app.sessions()).find((x) => !before.has(x.id) && x.state === "ready"), 30_000, 150);
  await page.waitForTimeout(1000);
  expect((await app.events("kd:session")).filter((e) => e.data?.what === "ended" && e.data?.session === again.id)).toEqual([]);
  await expect(app.composer()).toBeEnabled();
  await app.sendMessage("a first message at last");
  await app.waitForText("Fake reply to: a first message at last");
  const now = await rows(app);
  expect(now.filter((r) => r.endsWith(" · ended")), now.join(" | ")).toEqual([]);
  await app.screenshot("close-05-empty-reopened");
});

/** Ends a session's core as a crash does (the window did not ask), and waits for its end. */
async function crash(app: App, id: string): Promise<void> {
  const pid = (await app.sessions()).find((s) => s.id === id)?.pid;
  expect(pid, `${id} runs`).toBeTruthy();
  process.kill(pid!);
  await app.waitForEvent("kd:session", (d) => d.what === "ended" && d.session === id);
}

test("Settings adds a server while the session on screen has ended, and a new session in the project uses it", async ({ launch }) => {
  test.setTimeout(240_000);
  const second = await FakeModel.start({ models: [{ id: "second-model", context: 32768, loaded: true }], default: { reply: [{ text: "Second server says: {{user}}" }] } });
  try {
    const app = await launch({ script });
    const page = app.page;
    page.setDefaultTimeout(15_000);
    const first = await app.waitReady();
    await app.sendMessage("hello one");
    await app.waitForText("Fake reply to: hello one");
    const other = await newSessionHere(app);

    // The first one's core ends unasked; its row shows it (a crash is shown first), the other still runs.
    await crash(app, first);
    await row(app, "hello one").locator("button.session").click();
    await expect(page.locator(".ended")).toContainText("stopped unexpectedly");
    // Its message box says it takes nothing, never "Ask Kyro to do something" and "Enter sends" (review ux q02).
    await expect(app.composer()).toBeDisabled();
    await expect(app.composer()).toHaveAttribute("placeholder", "This session has ended · Open it again to go on");
    await expect(page.locator('[id^="kdc-hint-"]')).toHaveText("Nothing typed here is sent: the session has ended");
    // Settings reads Kyro's settings through the session that runs: Add a server is there.
    let models = await openSettings(app, "models");
    await expect(models.getByRole("button", { name: "Add a server" })).toBeVisible();
    await app.screenshot("close-06-settings-through-another-session");
    await page.keyboard.press("Escape");
    await expect(page.locator("[data-testid=settings]")).toBeHidden();

    // No session runs at all: Settings starts one in the project, and stays open.
    await crash(app, other);
    models = await openSettings(app, "models");
    const start = models.getByRole("button", { name: "Start a session in project" });
    await expect(start).toBeVisible();
    const before = new Set((await app.sessions()).map((s) => s.id));
    await start.click();
    const started = await until("the session Settings started", async () => (await app.sessions()).find((x) => !before.has(x.id) && x.state === "ready"), 30_000, 150);
    await expect(models.getByRole("button", { name: "Add a server" })).toBeVisible();
    await expect(page.locator("[data-testid=settings]")).toBeVisible();

    // Add a server by address (its key built here), then chat through it in a new session in the project.
    await models.getByRole("button", { name: "Add a server" }).click();
    await drive(page, [
      { title: /Connect a (model )?server/i, pick: /^Any server by address/ },
      { title: /^Server address/i, text: second.url },
      { title: /^API key/i, text: ["e2e", "second", String(Date.now())].join("-") },
      { title: /Name this server/i, text: "second" },
      { title: /^Choose a model|Which model/i, pick: /second-model/ },
      { title: /^Use .*for|Use it/i, pick: /./ },
    ]);
    await expect(models.locator(".item.srv").filter({ hasText: "second" })).toBeVisible();
    await app.screenshot("close-07-server-added");
    await page.keyboard.press("Escape");
    await expect(page.locator("[data-testid=settings]")).toBeHidden();
    expect(started.id).toBeTruthy();
    await newSessionHere(app);
    await expect(app.composer()).toBeEnabled();
    await app.sendMessage("through the new server");
    await app.waitForText("Second server says: through the new server");
  } finally {
    await second.stop();
  }
});

test("On start: Reopen goes on with the conversation left at the last quit", async ({ launch }) => {
  test.setTimeout(180_000);
  const fake = await FakeModel.start(script);
  try {
    const a = await launch({ fake, script, prefs: { onStart: "reopen" } });
    await a.sendMessage("first words");
    await a.waitForText("Fake reply to: first words");
    const conv = (await a.sessions())[0].conversation;
    expect(conv).toMatch(/\.jsonl$/i);
    await a.quit({ keep: true });
    // Started again in the same home with no folder named: the last project's last conversation.
    const b = await launch({ fake, home: a.home, folder: false, waitReady: true });
    const s = (await b.sessions())[0];
    expect(s.conversation.toLowerCase(), "the conversation it goes on with").toBe(conv.toLowerCase());
    await b.waitForText("Fake reply to: first words");
    await expect(b.composer()).toBeEnabled();
    await b.sendMessage("second words");
    await b.waitForText("Fake reply to: second words");
    await b.screenshot("close-08-reopened-at-start");
  } finally {
    await fake.stop();
  }
});
