// The composer in the real window (design spec 6, boards ComposerOptions,
// ComposerAttach, ComposerContext, ComposerStates): the Options popover's
// every control changing the session for real, the Attach popover's every
// way in reaching the model, the Context popover and Compact now, and the
// box's states: the welcome, the slash and @ menus, history, Esc Esc,
// new lines, shell mode (! seen by Kyro, !! kept from it), a long paste,
// a dropped file, Bypass's look, held typing under a card, no model and
// the weekly limit. Desktop calls (file pickers, the editor, the screen
// capture) are answered in the page, never reaching the tester's desktop.

import { writeFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { box, catchCalls, control, escape, files, idle, model, readJSON, script, settingsFile, shot, state, waitCaught } from "./session-lib.ts";

const dark = { theme: "dark", motion: "full", thinking: "collapsed" };

// A 1×1 PNG.
const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");

/** The composer's script: the session one, plus replies that say what reached the model. */
const seeing: Script = {
  ...script,
  models: [{ ...model, vision: true }, { id: "other-model", context: 65536, loaded: true }],
  turns: [
    { name: "saw-hidden", match: { user: "(?i)^did you see", any: "hidden-ok" }, reply: [{ text: "I saw hidden-ok." }] },
    { name: "saw-shell", match: { user: "(?i)^did you see", any: "seen-ok" }, reply: [{ text: "I saw seen-ok." }] },
    { name: "saw-none", match: { user: "(?i)^did you see" }, reply: [{ text: "I saw nothing." }] },
    // the newest message's own words and files (the request's history keeps the earlier ones)
    { name: "picture", match: { images: true }, reply: [{ text: "I see a picture." }] },
    { name: "app-file", match: { user: "export const x = 1" }, reply: [{ text: "Got app.ts." }] },
    { name: "long-paste", match: { user: "PASTED-LINE-40" }, reply: [{ text: "Got the pasted text." }] },
    { name: "notes", match: { user: "alpha" }, reply: [{ text: "The notes say alpha." }] },
    { name: "planned", match: { user: "(?i)\\[/plan\\]" }, reply: [{ text: "Planning first, as asked." }] },
    ...(script.turns ?? []),
  ],
};

test("Options: mode, model, effort, subagents, show thinking, plan first, a goal, review plans, the defaults link", async ({ launch }) => {
  const app = await launch({ script: seeing, files, prefs: dark, git: true });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const optionsButton = box(page).getByRole("button", { name: /^Options for this session/ });
  const opts = page.getByRole("dialog", { name: "Options for this session" });

  await optionsButton.click();
  await expect(opts).toBeVisible();
  await expect(opts.getByRole("heading", { name: "Permission mode" })).toBeVisible();
  // its left edge on the message card's, whatever the column's width
  const card = (await box(page).getByRole("group", { name: "Message" }).boundingBox())!;
  expect(Math.abs((await opts.boundingBox())!.x - card.x)).toBeLessThanOrEqual(2);
  await shot(app, "composer-options");

  // Permission mode: Auto, then Bypass (its look and toast on the box).
  const modeGroup = opts.getByRole("radiogroup", { name: "Permission mode" });
  await modeGroup.getByRole("radio", { name: /Auto/ }).click();
  await expect.poll(() => control(app, id, "mode")).toBe("auto");
  await modeGroup.getByRole("radio", { name: /Bypass/ }).click();
  await expect.poll(() => control(app, id, "mode")).toBe("bypass");
  await expect(box(page).locator(".frame.bypass")).toBeVisible();
  await expect(box(page).getByRole("status").filter({ hasText: "Bypass on" })).toContainText("this session · tools run unasked");
  await modeGroup.getByRole("radio", { name: /Ask/ }).click();
  await expect.poll(() => control(app, id, "mode")).toBe("ask");
  // Bypass off again: its toast goes with it (it stayed its 5 s, saying Bypass on)
  await expect(box(page).getByRole("status").filter({ hasText: "Bypass on" })).toBeHidden({ timeout: 2000 });

  // Effort: high, for this session.
  const effort = opts.getByRole("radiogroup", { name: "Reasoning effort" });
  await effort.getByRole("radio", { name: /^high/i }).click();
  await expect.poll(() => control(app, id, "effort")).toBe("high");
  await expect(optionsButton).toContainText("high");

  // Subagents at once: 2.
  const agents = opts.getByRole("radiogroup", { name: "Subagents at once" });
  if (await agents.count()) {
    await agents.getByRole("radio", { name: "2" }).click();
    await expect.poll(() => control(app, id, "agents")).toBe("2");
  }

  // Show thinking: Full (the window's own pref).
  await opts.getByRole("radiogroup", { name: "Show thinking" }).getByRole("radio", { name: /Full/ }).click();
  await expect.poll(() => readJSON(join(app.home.dir, "desktop", "prefs.json"))?.thinking).toBe("full");

  // Review plans first: the engine's setting, saved in settings.json.
  const review = opts.getByRole("switch", { name: "Review plans first" });
  const was = (await review.getAttribute("aria-checked")) === "true";
  await review.click();
  await expect.poll(() => JSON.stringify(readJSON(settingsFile(app)) ?? {})).toMatch(was ? /"plan_?review"\s*:\s*false|planreview/i : /plan_?review/i);
  await expect(review).toHaveAttribute("aria-checked", was ? "false" : "true");

  // The main model: the flyout, another model.
  await opts.getByRole("button", { name: /^Main/ }).click();
  const other = page.getByRole("dialog", { name: "Choose a model" }).getByRole("button", { name: /other-model/ });
  await expect(other).toBeVisible();
  await shot(app, "composer-options-model-flyout");
  await other.click();
  await expect.poll(async () => String(await control(app, id, "model"))).toMatch(/other-model/);
  await expect(page.getByRole("contentinfo", { name: "Status" })).toContainText("other-model");
  await page.keyboard.press("Escape");
  await expect(opts).toBeHidden();

  // Plan first: the next message plans (/plan) before anything changes.
  await page.keyboard.press("Control+.");
  await expect(opts).toBeVisible();
  await opts.getByRole("switch", { name: "Plan first" }).click();
  await page.keyboard.press("Escape");
  await expect(optionsButton).toContainText(/plan/i);
  await app.sendMessage("make the page faster");
  await expect.poll(async () => (await app.fake!.chats()).some((r) => /\[\/plan\][\s\S]*make the page faster/.test(r.user ?? "")), { timeout: 20_000 }).toBe(true);
  await idle(app, id).catch(() => undefined);
  await escape(page);

  // Set a goal…: the box turns to the goal.
  await page.keyboard.press("Control+.");
  await opts.getByRole("button", { name: /Set a goal/ }).click();
  await expect(opts).toBeHidden();
  await expect(app.composer()).toHaveAttribute("placeholder", "What must be true when Kyro is done?");
  await expect(box(page).getByRole("button", { name: "Leave goal mode" })).toBeVisible();
  await shot(app, "composer-goal-mode");
  await box(page).getByRole("button", { name: "Leave goal mode" }).click();

  // Defaults in Settings: the Settings page on Models.
  await page.keyboard.press("Control+.");
  await opts.getByRole("button", { name: /Defaults in Settings/ }).click();
  await app.waitForText("Models and servers");
  await page.keyboard.press("Escape");
});

test("Attach: @ search, Files, Picture, Long text, Capture, Run a command, Write in your editor, each reaching the model", async ({ launch }) => {
  const app = await launch({ script: seeing, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const pic = join(app.home.project, "shot.png");
  writeFileSync(pic, png);
  await catchCalls(app, {
    PickFiles: [join(app.home.project, "src", "app.ts")],
    EditText: "text from the editor",
  });
  const attach = page.getByRole("dialog", { name: "Attach" });
  const tray = box(page).getByRole("list", { name: "Attached" });

  // @ search: notes.txt goes into the tray; the model gets its contents.
  await page.keyboard.press("Control+u");
  await expect(attach).toBeVisible();
  await attach.getByPlaceholder("Search project files").fill("notes");
  await expect(attach.getByRole("option", { name: /notes\.txt/ })).toBeVisible();
  // each file with its size at the right (design spec 6d)
  await expect(attach.getByRole("option", { name: /notes\.txt/ })).toContainText("11 B");
  await shot(app, "composer-attach");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Escape");
  await expect(tray).toContainText("notes.txt");
  await expect(box(page).getByRole("button", { name: "Attach (1 attached)" })).toBeVisible();
  await app.sendMessage("what do the notes say");
  await app.waitForText("The notes say alpha.");
  await idle(app, id);
  // the file's mention is the chip-styled token the box drew (design spec 6e)
  await expect(page.getByRole("log", { name: "Conversation" }).locator("[data-kind=user_message] code.at").first()).toHaveText("@notes.txt");
  expect((await app.fake!.chats()).at(-1)?.user).toContain("notes.txt");

  // Files…: the system's picker (answered in the page) gives src/app.ts; its contents reach the model.
  await page.keyboard.press("Control+u");
  await attach.getByRole("button", { name: /Files…/ }).click();
  expect((await waitCaught(app, "PickFiles"))[0]).toMatchObject({ title: "Attach files" });
  // a text file goes into the tray (or as a mention in the text)
  await expect.poll(async () => (await tray.innerText().catch(() => "")) + " " + (await app.composer().inputValue())).toMatch(/app\.ts/);
  await app.composer().focus();
  await app.composer().press("End");
  await app.composer().pressSequentially(" read it");
  await app.composer().press("Enter");
  await app.waitForText("Got app.ts.");
  await idle(app, id);
  // the message shows as written, on one line: no line of its own for the
  // file's mention; the file is the chip under it
  const sent = page.getByRole("log", { name: "Conversation" }).locator("[data-kind=user_message]").last();
  expect(await sent.locator(".bubble").innerText()).not.toContain("\n");
  await expect(sent.locator(".under")).toContainText("app.ts");

  // Picture…: a picture in the tray as a thumbnail; the model gets it as an image.
  await catchCalls(app, { PickFiles: [pic] });
  await page.keyboard.press("Control+u");
  await attach.getByRole("button", { name: /Picture…/ }).click();
  await expect(tray.locator("img")).toBeVisible();
  await shot(app, "composer-attach-picture-tray");
  await app.sendMessage("look at this");
  await app.waitForText("I see a picture.");
  await idle(app, id);
  expect((await app.fake!.chats()).at(-1)?.images ?? 0).toBeGreaterThan(0);

  // Long text…: a paste chip; the model gets the text whole.
  const long = Array.from({ length: 60 }, (_, i) => `PASTED-LINE-${i}`).join("\n");
  await page.keyboard.press("Control+u");
  await attach.getByRole("button", { name: /Long text…/ }).click();
  await attach.getByPlaceholder(/Paste or write the text/).fill(long);
  await attach.getByRole("button", { name: "Attach", exact: true }).click();
  await expect(tray).toContainText("Pasted text 1");
  await expect(box(page)).toContainText("the paste goes with the message as an attachment");
  await app.sendMessage("use the paste");
  await app.waitForText("Got the pasted text.");
  await idle(app, id);

  // Capture part of the screen: the window's capture (answered in the page) lands in the tray.
  const captured = await app.call("AttachData", "capture.png", "image/png", png.toString("base64"));
  await catchCalls(app, { CaptureScreen: captured });
  await page.keyboard.press("Control+u");
  await attach.getByRole("button", { name: /Capture part of the screen/ }).click();
  await waitCaught(app, "CaptureScreen");
  await expect(tray.locator("img")).toBeVisible();
  await tray.getByRole("button", { name: /Remove/ }).first().click();
  await expect(tray).toBeHidden();

  // Write in your editor: the text comes back from the editor into the box.
  await page.keyboard.press("Control+u");
  await attach.getByRole("button", { name: /Write in your editor/ }).click();
  await waitCaught(app, "EditText");
  await expect(app.composer()).toHaveValue("text from the editor");
  await app.composer().fill("");

  // Run a command: the shell mode; Keep it from Kyro turns it to !!.
  await page.keyboard.press("Control+u");
  await attach.getByRole("button", { name: /Run a command/ }).click();
  await expect(box(page)).toContainText(/Shell · in project/);
  await box(page).getByRole("switch", { name: "Keep it from Kyro" }).click();
  await expect(box(page)).toContainText("Shell · not shown to Kyro");
  await box(page).getByRole("button", { name: "Leave shell mode" }).click();
  await expect(app.composer()).toHaveAttribute("placeholder", /Ask Kyro to do something/);
});

test("Context: the figures, nothing to compact yet, Compact now with what to keep; the status bar meter opens it", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const ctx = page.getByRole("dialog", { name: "Context" });
  await page.keyboard.press("Control+i");
  await expect(ctx).toBeVisible();
  await expect(ctx).toContainText(/of 128k used/);
  await expect(ctx).toContainText(/left until compaction/);
  await expect(ctx.getByRole("button", { name: /Compact now/ })).toHaveAttribute("aria-disabled", "true");
  await expect(ctx).toContainText("Nothing to compact yet.");
  await page.keyboard.press("Escape");
  await expect(ctx).toBeHidden();

  for (const m of ["first message here", "second message here"]) {
    await app.sendMessage(m);
    await app.waitForText(`Fake reply to: ${m}`);
    await idle(app, id);
  }
  // the status bar's meter says the composer's figure ("7.4k / 131k" both) and opens the same popover
  const meter = page.getByRole("contentinfo", { name: "Status" }).getByRole("button", { name: /^Context:/ });
  await expect(meter).toContainText((await box(page).locator(".ctx .figs").innerText()).trim());
  await meter.click();
  await expect(ctx).toBeVisible();
  await expect(ctx.getByRole("button", { name: /Compact now/ })).not.toHaveAttribute("aria-disabled", "true");
  await ctx.getByPlaceholder("what the summary must keep word for word").fill("the word banana");
  // its right edge on the message card's
  const card = (await box(page).getByRole("group", { name: "Message" }).boundingBox())!;
  const pop = (await ctx.boundingBox())!;
  expect(Math.abs(pop.x + pop.width - (card.x + card.width))).toBeLessThanOrEqual(2);
  await shot(app, "composer-context");
  await ctx.getByRole("button", { name: /Compact now/ }).click();
  await expect.poll(async () => (await app.transcript(id)).items.some((i) => i.kind === "compacted"), { timeout: 40_000 }).toBe(true);
  await idle(app, id);
  // the summary request carried what to keep
  expect((await app.fake!.chats()).some((r) => /banana/.test(JSON.stringify(r)))).toBe(true);
  await app.waitForText(/Conversation compacted/);
});

test("the box: the welcome, the slash menu, the @ menu, history, Esc Esc rewinds, new lines", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const composer = app.composer();

  // The welcome names the model and the mode.
  await app.waitForText("Ready when you are");
  await expect(page.locator("[data-kind=welcome]")).toContainText(/fake-model on fake · 128k context/);
  await expect(page.locator("[data-kind=welcome]")).toContainText(/project · Ask/);
  await shot(app, "composer-welcome");

  // "/" opens the grouped list above the box; typing filters; Tab completes; Enter runs.
  await composer.fill("/");
  const slash = box(page).getByRole("listbox");
  await expect(slash).toBeVisible();
  await expect(box(page)).toContainText("Enter runs it · Tab completes · Esc closes the list");
  await shot(app, "composer-slash-menu");
  await composer.fill("/dif");
  await expect(slash.getByRole("option").first()).toContainText("/diff");
  await composer.press("Tab");
  await expect(composer).toHaveValue("/diff ");
  await composer.press("Escape");
  await expect(slash).toBeHidden();
  await composer.press("Escape");
  await expect(composer).toHaveValue("");
  await composer.fill("/hel");
  await composer.press("Enter");
  await expect(page.getByRole("dialog", { name: /Keys and commands/ })).toBeVisible();
  await page.keyboard.press("Escape");

  // "@" lists project files; Enter puts the mention in the text.
  await composer.click();
  await composer.fill("look at @no");
  const rows = box(page).getByRole("listbox", { name: /Project files matching/ });
  await expect(rows.getByRole("option", { name: /notes\.txt/ })).toBeVisible();
  await shot(app, "composer-at-menu");
  await composer.press("Enter");
  await expect(composer).toHaveValue("look at @notes.txt ");

  // Shift Enter and "\" Enter: new lines, not a send.
  await composer.press("Shift+Enter");
  await composer.pressSequentially("second line\\");
  await composer.press("Enter");
  await expect(composer).toHaveValue("look at @notes.txt \nsecond line\n");
  await composer.fill("");

  // History: ↑ brings the last message back, ↓ the draft; Ctrl R lists them.
  await app.sendMessage("history one");
  await app.waitForText("Fake reply to: history one");
  await idle(app, id);
  await app.sendMessage("history two");
  await app.waitForText("Fake reply to: history two");
  await idle(app, id);
  await composer.click();
  await composer.press("ArrowUp");
  await expect(composer).toHaveValue("history two");
  await composer.press("ArrowUp");
  await expect(composer).toHaveValue("history one");
  await composer.press("ArrowDown");
  await composer.press("ArrowDown");
  await expect(composer).toHaveValue("");
  await page.keyboard.press("Control+r");
  const hist = page.getByRole("dialog", { name: "Messages you sent here" });
  await expect(hist).toContainText("history one");
  await hist.getByText("history one").first().click();
  await expect(composer).toHaveValue("history one");
  await composer.fill("");

  // Esc Esc on an empty box: the rewind list.
  await composer.click();
  await composer.press("Escape");
  await composer.press("Escape");
  await app.waitForText("Go back to before which message?");
  await shot(app, "composer-esc-esc-rewind");
  await page.waitForTimeout(800);
  await page.keyboard.press("Escape");
  await expect(page.getByText("Go back to before which message?")).toBeHidden();
});

test("shell mode: ! runs a command Kyro sees, !! one it does not", async ({ launch }) => {
  const app = await launch({ script: seeing, files, prefs: dark, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const composer = app.composer();

  await composer.fill("!");
  await expect(box(page)).toContainText(/Shell · in project/);
  await expect(composer).toHaveAttribute("placeholder", /Run a command in project/);
  await composer.pressSequentially("echo seen-ok");
  await shot(app, "composer-shell-mode");
  await composer.press("Enter");
  await app.waitForText("seen-ok");
  await idle(app, id);
  await app.sendMessage("did you see it?");
  await app.waitForText("I saw seen-ok.");
  await idle(app, id);

  await composer.fill("!!");
  await expect(box(page)).toContainText("Shell · not shown to Kyro");
  await composer.pressSequentially("echo hidden-ok");
  await composer.press("Enter");
  await app.waitForText("hidden-ok");
  await idle(app, id);
  await app.sendMessage("did you see this one?");
  // the model's request has the first command (seen-ok), not the second
  await expect.poll(async () => (await app.fake!.chats()).at(-1)?.turn, { timeout: 20_000 }).toBe("saw-shell");
  await idle(app, id);
  expect(await page.getByRole("log", { name: "Conversation" }).innerText()).not.toContain("I saw hidden-ok.");
  // Backspace on an empty shell box leaves the mode.
  await composer.fill("!");
  await composer.press("Backspace");
  await expect(composer).toHaveAttribute("placeholder", /Ask Kyro to do something/);
});

test("a long paste becomes a chip, a dropped file lands in the tray, both reach the model", async ({ launch }) => {
  const app = await launch({ script: seeing, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const tray = box(page).getByRole("list", { name: "Attached" });
  const long = Array.from({ length: 60 }, (_, i) => `PASTED-LINE-${i}`).join("\n");
  await app.composer().focus();
  await app.composer().evaluate((el, text) => {
    const dt = new DataTransfer();
    dt.setData("text/plain", text);
    el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  }, long);
  await expect(tray).toContainText("Pasted text 1");
  await expect(tray).toContainText(/60 lines/);
  await shot(app, "composer-paste-chip");
  await app.sendMessage("about the paste");
  await app.waitForText("Got the pasted text.");
  await idle(app, id);

  // A file dragged over the window: the drop overlay; dropped, it is attached.
  await page.evaluate(() => {
    const dt = new DataTransfer();
    dt.items.add(new File(["alpha\nbeta\n"], "dropped.txt", { type: "text/plain" }));
    window.dispatchEvent(new DragEvent("dragenter", { dataTransfer: dt, bubbles: true, cancelable: true }));
    window.dispatchEvent(new DragEvent("dragover", { dataTransfer: dt, bubbles: true, cancelable: true }));
    (window as any).__kdsDrop = dt;
  });
  await expect(page.getByText("Drop to attach")).toBeVisible();
  await shot(app, "composer-drop-overlay");
  await page.evaluate(() => window.dispatchEvent(new DragEvent("drop", { dataTransfer: (window as any).__kdsDrop, bubbles: true, cancelable: true })));
  await expect(page.getByText("Drop to attach")).toBeHidden();
  await expect(tray).toContainText("dropped.txt");
  await app.sendMessage("read the dropped file");
  await app.waitForText("The notes say alpha.");
});

test("Bypass's look: the » mark, the toast, the flowing edge while working, the unasked count", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark, git: true });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.composer().focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Shift+Tab");
  await expect.poll(() => control(app, id, "mode")).toBe("bypass");
  await expect(box(page).locator(".mark.bypass")).toHaveText("»");
  await expect(box(page).getByRole("status").filter({ hasText: "Bypass on" })).toBeVisible();
  await shot(app, "composer-bypass");
  // a delete, which Auto would have asked about, runs unasked and counts
  await app.sendMessage("delete the notes");
  await app.waitForText("Done:");
  await idle(app, id);
  const bar = page.getByRole("contentinfo", { name: "Status" });
  await expect(bar).toContainText("1 unasked");
  await expect(page.getByRole("log", { name: "Conversation" }).getByText("UNASKED").first()).toBeVisible();
  // while it works the edge flows
  await app.sendMessage("slow reply please");
  await expect(box(page).locator(".kd-flow")).toBeVisible();
  // the toast, while it shows, sits above the activity strip, never over its Stop
  const strip = box(page).getByRole("status").filter({ hasText: /Working|Writing|Thinking/ });
  const toast = box(page).getByRole("status").filter({ hasText: "Bypass on" });
  if (await toast.isVisible()) {
    const t = (await toast.boundingBox())!;
    const s = (await strip.getByRole("button", { name: /Stop/ }).boundingBox())!;
    expect(t.y + t.height).toBeLessThanOrEqual(s.y + 1);
  }
  await shot(app, "composer-bypass-working");
  await page.keyboard.press("Escape");
  await idle(app, id);
  await expect(box(page).locator(".kd-flow")).toHaveCount(0);
});

test("held typing: keys typed as a card appears stay in the message, which comes back after the answer", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.composer().fill("ask me something");
  await app.composer().press("Enter");
  await app.composer().pressSequentially("and also the readme", { delay: 60 });
  await expect(page.locator(".kdp-held")).toContainText("kept in your message");
  await shot(app, "composer-held-typing");
  await page.waitForTimeout(1800);
  const option = page.getByRole("radio").filter({ hasText: /^\s*2\s/ }).first();
  await option.click();
  await app.waitForText("You answered");
  await idle(app, id);
  await expect(app.composer()).toHaveValue(/and also the readme/);
});

test("no model chosen: the box says so, a message is refused and Options opens on the model", async ({ launch }) => {
  // the chosen model is gone from its server: the session has none
  const app = await launch({ script, files, prefs: dark, model: "gone-model" });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await expect(box(page)).toContainText("No model is chosen. Pick one in Options.");
  await expect(page.getByRole("contentinfo", { name: "Status" })).toContainText("no model chosen");
  await expect(box(page).getByRole("button", { name: /^Options for this session: ask mode, no model chosen/ })).toBeVisible();
  await shot(app, "composer-no-model");
  await app.sendMessage("hello");
  // refused: the box says why in the window's words (never "the terminal") and keeps the text; nothing reached the model
  await expect(box(page).getByRole("status")).toContainText(/has no model "gone-model".*Change the server in Settings › Models and servers/);
  expect(await app.screenText()).not.toMatch(/in the terminal|\/settings → Servers and keys/);
  await expect(app.composer()).toHaveValue("hello");
  expect((await app.fake!.chats()).length).toBe(0);
  // a model picked in Options: the message goes
  await page.keyboard.press("Control+.");
  await page.getByRole("dialog", { name: "Options for this session" }).getByRole("button", { name: /^Main/ }).click();
  await page.getByRole("dialog", { name: "Choose a model" }).getByRole("button", { name: /fake-model/ }).click();
  await expect.poll(async () => String((await app.transcript(id)).state.status?.state)).toMatch(/^(idle|ready)$/);
  await app.sendMessage("hello");
  await app.waitForText("Fake reply to: hello");
});

test("the weekly limit: the note and the status bar say it, a message waits for the reset", async ({ launch }) => {
  const reset = Math.floor(Date.now() / 1000) + 3 * 86400;
  const app = await launch({
    script: { ...script, turns: [{ name: "limit", match: { user: "(?i)^limit" }, headers: { "x-kyro-week-used-percent": "100", "x-kyro-last-turn": "1", "anthropic-ratelimit-unified-reset": String(reset) }, reply: [{ text: "That was the last one this week." }] }, ...(script.turns ?? [])] },
    files,
    prefs: dark,
  });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("limit test");
  await app.waitForText("That was the last one this week.");
  await idle(app, id);
  await expect(box(page)).toContainText(/Weekly limit reached · resets /);
  await expect(box(page)).toContainText("sends after");
  await expect(page.getByRole("contentinfo", { name: "Status" })).toContainText(/Kyro limit reached · resets /);
  await shot(app, "composer-weekly-limit");
  expect((await state(app, id)).status?.week_used_percent).toBe(100);
});

