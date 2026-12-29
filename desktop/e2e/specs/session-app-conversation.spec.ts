// The conversation in the real window (design spec 7, boards Main and
// Streaming): a reply's Markdown with its code and links, the copy
// buttons, thinking by the Show thinking pref, every tool row kind with
// its real effect on the project, the turn's footer opening the Changes
// view, notices, a refusal, a server error, a side answer, the find bar,
// the "lines below" pill and compaction. The fake model plays each
// behaviour (session-lib.ts); desktop calls (browser, clipboard) are
// caught in the page, never reaching the tester's desktop.

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { catchCalls, countIn, files, idle, prefsFile, readJSON, script, shot, waitCaught, waitPrefs } from "./session-lib.ts";

const dark = { theme: "dark", motion: "full", thinking: "collapsed" };

test("a reply's Markdown: headings, lists, a table, code with its copy button, a link that opens in the browser, Copy", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await catchCalls(app, { OpenExternal: null, ClipboardWrite: null });

  await app.sendMessage("markdown please");
  await app.waitForText("Release notes");
  await idle(app, id);
  const log = page.getByRole("log", { name: "Conversation" });
  const md = log.locator(".md").last();
  await expect(md.getByRole("heading", { name: "Release notes" })).toBeVisible();
  await expect(md.getByRole("heading", { name: "Steps" })).toBeVisible();
  await expect(md.locator("strong", { hasText: "bold" })).toBeVisible();
  await expect(md.locator("em", { hasText: "italic" })).toBeVisible();
  await expect(md.locator("code", { hasText: "inline code" })).toBeVisible();
  await expect(md.locator("ol li")).toHaveCount(2);
  await expect(md.locator("blockquote")).toContainText("a quoted line");
  await expect(md.getByRole("table")).toContainText("alpha");
  await expect(md.locator("pre code")).toContainText("package main");
  // highlighting loads on demand and colours the Go keywords
  await expect(md.locator("pre code .hljs-keyword").first()).toBeVisible({ timeout: 10_000 });
  // no raw HTML or script reaches the page from a reply
  expect(await md.locator("script, iframe").count()).toBe(0);
  await shot(app, "conversation-markdown-reply");

  // The link opens in the browser, never in the window.
  const link = md.getByRole("link", { name: "link" });
  await expect(link).toHaveAttribute("title", /https:\/\/example\.com\/docs/);
  const url = page.url();
  await link.click();
  expect((await waitCaught(app, "OpenExternal"))[0]).toBe("https://example.com/docs");
  expect(page.url()).toBe(url);

  // A code block's own Copy copies that block; the reply's Copy the reply; each says so.
  await md.locator("figure").hover();
  await md.locator("button.md-copy").first().click();
  expect(String((await waitCaught(app, "ClipboardWrite", (t) => /package main/.test(t)))[0])).not.toContain("Release notes");
  await expect(page.getByText(/Copied code block/).first()).toBeVisible();
  await log.locator(".reply").last().hover();
  await log.getByRole("button", { name: "Copy", exact: true }).last().click();
  expect(String((await waitCaught(app, "ClipboardWrite", (t) => /^# Release notes/.test(t)))[0])).toContain("| alpha | 1 |");
  await expect(page.getByText(/Copied \d+ lines/).first()).toBeVisible();
});

test("thinking: Ctrl T opens the newest thought and closes it, Show thinking Full and Hidden in Options", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("think about it");
  await app.waitForText("Thought it through: option two.");
  await idle(app, id);
  // A short thought folds away (the fold is for thoughts of 10 s or more).
  expect(await countIn(app, "Let me weigh the two options")).toBe(0);
  // Ctrl T opens it, in full.
  await page.keyboard.press("Control+t");
  await expect(page.getByText("Let me weigh the two options carefully before answering.")).toBeVisible();
  await shot(app, "conversation-thinking-open");
  await page.keyboard.press("Control+t");
  await expect(page.getByText("Let me weigh the two options carefully before answering.")).toBeHidden();

  // Options › Show thinking: Full shows every thought open (dimmed), Hidden none; the pref is saved.
  await page.keyboard.press("Control+.");
  const opts = page.getByRole("dialog", { name: "Options for this session" });
  await expect(opts).toBeVisible();
  const show = opts.getByRole("radiogroup", { name: "Show thinking" });
  await show.getByRole("radio", { name: /Full/ }).click();
  await waitPrefs(app, (p) => p.thinking === "full");
  await expect(page.locator(".open.dim").getByText("Let me weigh the two options")).toBeVisible();
  await shot(app, "conversation-thinking-full");
  await show.getByRole("radio", { name: /Hidden/ }).click();
  await waitPrefs(app, (p) => p.thinking === "hidden");
  await page.keyboard.press("Escape");
  await expect(page.getByText("Let me weigh the two options")).toBeHidden();
  await page.keyboard.press("Control+t");
  await expect(page.getByText("Let me weigh the two options")).toBeHidden();
  expect(readJSON(prefsFile(app))?.thinking).toBe("hidden");
});

test("a reply whose words are all in its thinking: the turn ends saying so, its thought folded under the tile, never in silence", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("say hello in five words");
  await app.waitForText("ended its turn with no reply, only its thinking: Ctrl T shows it.");
  await idle(app, id);
  const log = page.getByRole("log", { name: "Conversation" });
  await expect(log).toContainText("fake-model ended its turn with no reply, only its thinking: Ctrl T shows it.");
  // no reply block of its own, no raw suggestion; the input box offers the suggestion as usual
  expect(await log.locator(".md").count()).toBe(0);
  await expect(log).not.toContainText("<next>");
  await expect(app.composer()).toHaveAttribute("placeholder", "what can you do?");
  // the thought, short as it is, shows folded and opens on a click
  const fold = log.getByRole("button", { name: /^Thought/ });
  await expect(fold).toBeVisible();
  await shot(app, "conversation-wordless-reply");
  await fold.click();
  await expect(log.getByText("A short hello. Hello from Kyro Desktop.")).toBeVisible();
  // a reply with words after it: nothing more is said, its short thought folds away as before
  await app.sendMessage("think about it");
  await app.waitForText("Thought it through: option two.");
  await idle(app, id);
  expect(await countIn(app, "ended its turn with no reply")).toBe(1);
  expect(await countIn(app, "Let me weigh the two options")).toBe(0);
});

test("a reply Kyro asked for again (its Checked block last) folds the first to one line: the summary shows once, the draft opens on a click", async ({ launch }) => {
  // As Kryo did live: the change proven, then a reply that goes on after its
  // "Checked:" block, which Kyro asks for again; the reply comes back whole.
  const draftScript: Script = {
    models: script.models,
    turns: [
      { name: "make", match: { user: "(?i)^make app\\.js" }, reply: [{ text: "Making it." }, { tool: "write_file", args: { file_path: "app.js", content: "console.log(1);\nconsole.log(2);\nconsole.log(3);\n" } }] },
      { name: "prove", match: { tool: "write_file" }, reply: [{ tool: "verify", args: { checks: ["node app.js"] } }] },
      { name: "draft", match: { tool: "verify" }, reply: [{ text: "Checked:\n- node app.js printed 1, 2 and 3\n\nRun it with node app.js; these are the draft's words." }] },
      { name: "again", match: { user: "(?s)^\\[Kyro\\] Your reply goes on after its" }, reply: [{ text: "Made app.js: run it with node app.js.\n\nChecked:\n- node app.js printed 1, 2 and 3" }] },
    ],
    default: { reply: [{ text: "Fake reply to: {{user}}" }] },
  };
  const app = await launch({ script: draftScript, files, git: true, prefs: dark, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const log = page.getByRole("log", { name: "Conversation" });
  await app.sendMessage("make app.js that prints 1, 2 and 3, and prove it");
  await app.waitForText("Made app.js: run it with node app.js.");
  await idle(app, id);
  expect((await app.fake!.chats()).some((r) => /goes on after its "Checked:"/.test(r.user ?? ""))).toBe(true);
  // The draft is marked, and folded: its words are not on screen, the summary once.
  const replies = (await app.transcript(id)).items.filter((i) => i.kind === "assistant_message" && /node app\.js/.test(String(i.fields.text ?? "")));
  expect(replies.map((r) => !!r.fields.draft)).toEqual([true, false]);
  const fold = log.getByRole("button", { name: /first draft of the reply below/i });
  await expect(fold).toBeVisible();
  await expect(fold).toHaveAttribute("aria-expanded", "false");
  await expect(log).not.toContainText("these are the draft's words");
  expect(await countIn(app, "printed 1, 2 and 3")).toBe(1);
  await shot(app, "conversation-draft-folded");
  // A click shows it, and folds it again.
  await fold.click();
  await expect(log.getByText("these are the draft's words", { exact: false })).toBeVisible();
  await log.getByRole("button", { name: "First draft" }).click();
  await expect(log).not.toContainText("these are the draft's words");
});

test("a Checks row whose failure is long keeps its own summary whole; the failure is what is cut", async ({ launch }) => {
  // As Kryo's live run showed: "Checks  the pr… · These checks only look at files …".
  const checkScript: Script = {
    models: script.models,
    turns: [
      { name: "make", match: { user: "(?i)^make app\\.js" }, reply: [{ tool: "write_file", args: { file_path: "app.js", content: "console.log(1);\nconsole.log(2);\nconsole.log(3);\n" } }] },
      { name: "look", match: { tool: "write_file" }, reply: [{ tool: "verify", args: { checks: ["grep -q console app.js"] } }] },
      { name: "told", match: { tool: "verify" }, reply: [{ text: "Not verified: the checks were refused." }] },
      { name: "asked", match: { user: "(?s)^\\[Kyro\\]" }, reply: [{ text: "Not verified: the checks were refused." }] },
    ],
    default: { reply: [{ text: "Fake reply to: {{user}}" }] },
  };
  const app = await launch({ script: checkScript, files, git: true, prefs: dark, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const log = page.getByRole("log", { name: "Conversation" });
  await app.sendMessage("make app.js and check it");
  await app.waitForText("Not verified: the checks were refused.");
  await idle(app, id);
  const row = log.locator(".tool").filter({ has: page.locator(".label", { hasText: /^Checks$/ }) }).last();
  await expect(row.locator(".disp")).toContainText("only look at files");
  const cut = await row.locator(".head").evaluate((h) => {
    const over = (sel: string) => {
      const el = h.querySelector(sel) as HTMLElement | null;
      return el ? el.scrollWidth > el.clientWidth + 1 : null;
    };
    return { sum: over(".sum"), disp: over(".disp"), text: (h.querySelector(".sum") as HTMLElement | null)?.innerText };
  });
  expect(cut.sum, `the summary "${cut.text}" is cut`).toBe(false);
  expect(cut.disp, "the long failure is the part cut").toBe(true);
  await row.scrollIntoViewIfNeeded();
  await shot(app, "conversation-checks-row-long-failure");
});

test("tool rows: write, edit, reads folded, a command's output, a failure and the task list, each really done", async ({ launch }) => {
  const app = await launch({ script, files, git: true, prefs: dark, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const log = page.getByRole("log", { name: "Conversation" });
  const row = (label: string, what: string) => log.locator(".tool").filter({ has: page.locator(".label", { hasText: new RegExp(`^${label}$`) }) }).filter({ hasText: what }).last();

  // Write: a new file, its row with its count; open it to the diff.
  await app.sendMessage("write a file");
  await app.waitForText("Done:");
  await idle(app, id);
  expect(readFileSync(join(app.home.project, "hello.txt"), "utf8")).toBe("Hello from the fake model.\n");
  const write = row("Write", "hello.txt");
  await expect(write).toContainText("new,");
  await expect(write).toContainText("+1");
  if ((await write.locator(".head").getAttribute("aria-expanded")) !== "true") await write.locator(".head").click();
  await expect(write).toContainText("Hello from the fake model.");

  // Edit: the file changed on disk, the row counts +1 −1, its diff marks both lines.
  await app.sendMessage("edit the notes");
  await app.waitForText(/Done:.*notes\.txt/s);
  await idle(app, id);
  expect(readFileSync(join(app.home.project, "notes.txt"), "utf8")).toBe("omega\nbeta\n");
  const edit = row("Edit", "notes.txt");
  await expect(edit).toContainText("+1");
  await expect(edit).toContainText("−1");
  if ((await edit.locator(".head").getAttribute("aria-expanded")) !== "true") await edit.locator(".head").click();
  await expect(edit).toContainText("alpha");
  await expect(edit).toContainText("omega");
  await shot(app, "conversation-tool-rows-write-edit");

  // Two reads fold into one row that opens to the files read.
  await app.sendMessage("read the readme and notes");
  await expect(log.locator(".reads").last()).toContainText(/Read\s*2 files/);
  await idle(app, id);
  const reads = log.locator(".reads .head").last();
  await reads.click();
  await expect(log.getByText("README.md").last()).toBeVisible();

  // A command: its exit code and its output.
  await app.sendMessage("shell it");
  await app.waitForText(/Done:[\s\S]*session-shell-ok/);
  await idle(app, id);
  const sh = row("Shell", "echo session-shell-ok");
  await expect(sh).toContainText("exit 0");
  if ((await sh.locator(".head").getAttribute("aria-expanded")) !== "true") await sh.locator(".head").click();
  await expect(sh.locator(".out")).toContainText("session-shell-ok");
  // Ctrl O on the row opens the output viewer with the same output.
  await sh.locator(".head").focus();
  await page.keyboard.press("Control+o");
  const viewer = page.getByRole("complementary", { name: "Tool output" });
  await expect(viewer).toBeVisible();
  await expect(viewer).toContainText("session-shell-ok");
  await shot(app, "conversation-output-viewer");
  await page.keyboard.press("Escape");
  await expect(viewer).toBeHidden();

  // A failing command: exit 3, open by itself.
  await app.sendMessage("fail now");
  await app.waitForText(/exit 3/);
  await idle(app, id);
  const fail = row("Shell", "exit 3");
  await expect(fail).toHaveAttribute("data-status", /error|done|attention/);
  await expect(fail.locator(".del", { hasText: "exit 3" })).toBeVisible();

  // The task list: its rows and their marks.
  await app.sendMessage("tasks for this");
  await app.waitForText("Write the change");
  await idle(app, id);
  for (const t of ["Read the code", "Write the change", "Run the tests"]) await expect(log.getByText(t).last()).toBeVisible();
  await shot(app, "conversation-tool-rows-shell-tasks");
  // every call reached the model as a tool result
  const results = (await app.fake!.chats()).filter((r) => r.last_role === "tool").map((r) => r.tool_name);
  for (const t of ["write_file", "edit", "read_file", "run_shell_command", "todo_write"]) expect(results).toContain(t);
});

test("the turn's footer: changed files open the Changes view, the figures; a turn that only talked has none", async ({ launch }) => {
  const app = await launch({ script, files, git: true, prefs: dark, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const log = page.getByRole("log", { name: "Conversation" });

  await app.sendMessage("hello there");
  await app.waitForText("Fake reply to: hello there");
  await idle(app, id);
  expect(await log.locator("[data-kind=turn_end]").count()).toBe(0);

  await app.sendMessage("write a file");
  await app.waitForText("Changed 1 file");
  await idle(app, id);
  const end = log.locator("[data-kind=turn_end]").last();
  await expect(end).toContainText(/1 tool call · /);
  await expect(end).toContainText("Not checked · Kyro has no checks it can run here");
  await shot(app, "conversation-turn-footer");
  // A proof that names much (a turn's pictures, each with its clicks, as
  // Kryo's did) wraps under itself: its icon stays whole on the first line
  // (it shrank to a dot, beside a word centred on three lines).
  const proof = await end.locator(".row.proof").first().evaluate((row) => {
    const text = row.querySelector("span:last-child") as HTMLElement;
    text.textContent = ("#1 / 1280×800, full page, after click on button \"Click me\", click on button \"Click me\" · ").repeat(4);
    const r = row.getBoundingClientRect();
    const icon = row.querySelector("svg")!.getBoundingClientRect();
    return { rowH: r.height, iconW: icon.width, iconTop: icon.top - r.top };
  });
  expect(proof.rowH).toBeGreaterThan(40);
  expect(proof.iconW).toBe(16);
  expect(proof.iconTop).toBeLessThanOrEqual(4);
  await end.getByRole("button", { name: /hello\.txt/ }).click();
  await expect(page.getByRole("tab", { name: "This turn" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByText("Hello from the fake model.").first()).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(app.composer()).toBeVisible();
});

test("notices: a mode change, a refusal said once, a server error, a side answer kept out of the conversation", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  // Shift Tab: Auto, its line in the conversation.
  await app.composer().focus();
  await page.keyboard.press("Shift+Tab");
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("auto");
  await app.waitForText(/Auto: free hand in the project/);

  await app.sendMessage("refuse this");
  await app.waitForText("The model declined to answer");
  await idle(app, id);
  expect(await countIn(app, "The model declined")).toBe(1);
  expect(await countIn(app, "I can't help with that.")).toBeLessThanOrEqual(1);

  await app.sendMessage("break it");
  await app.waitForText("the request was bad");
  await idle(app, id);
  await shot(app, "conversation-notices");

  // /btw: answered beside the work, in its own card; the conversation does not keep it.
  await app.sendMessage("/btw what time is it?");
  await expect(page.locator("[data-kind=side_answer]")).toContainText("Side answer · not in the conversation");
  await expect(page.locator("[data-kind=side_answer]")).toContainText("Fake reply to");
  await shot(app, "conversation-side-answer");
  await idle(app, id);
  await app.sendMessage("next one");
  await app.waitForText("Fake reply to: next one");
  const last = (await app.fake!.chats()).at(-1)!;
  expect(last.user).toBe("next one");
  // the side question is not among the messages the model gets next
  const body = await (await fetch(`${app.fake!.origin}/_fake/requests?since=0`)).json();
  expect(JSON.stringify(body.at(-1))).not.toContain("what time is it");
});

test("find in the conversation (Ctrl F), the lines-below pill and Ctrl End", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  for (const m of ["apple one", "banana two", "apple three"]) {
    await app.sendMessage(m);
    await app.waitForText(`Fake reply to: ${m}`);
    await idle(app, id);
  }
  await page.keyboard.press("Control+f");
  const find = page.getByRole("search");
  await expect(find).toBeVisible();
  await find.getByPlaceholder("Search in this conversation").fill("apple");
  await expect(find).toContainText(/4 found, newest first · 1 of 4/);
  await page.keyboard.press("Enter");
  await expect(find).toContainText("2 of 4");
  await find.getByRole("button", { name: "Newer result" }).click();
  await expect(find).toContainText("1 of 4");
  await shot(app, "conversation-find");
  await find.getByPlaceholder("Search in this conversation").fill("zebra");
  await expect(find).toContainText("Nothing found");
  await page.keyboard.press("Escape");
  await expect(find).toBeHidden();

  // A long reply; scrolled up, the pill says how much is below; a click follows again.
  await app.sendMessage("long reply please");
  await expect(page.getByRole("button", { name: /^Stop/ }).first()).toBeVisible();
  await idle(app, id, 60_000);
  const log = page.getByRole("log", { name: "Conversation" });
  await log.hover();
  await page.mouse.wheel(0, -4000);
  const pill = page.getByRole("button", { name: /lines? below/ });
  await expect(pill).toBeVisible();
  await shot(app, "conversation-lines-below");
  await pill.click();
  await expect(pill).toBeHidden();
  const atEnd = await log.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight < 30);
  expect(atEnd).toBe(true);
  await page.mouse.wheel(0, -3000);
  await expect(pill).toBeVisible();
  await log.focus();
  await page.keyboard.press("Control+End");
  await expect(pill).toBeHidden();
});

test("compaction: /compact asks the model for a summary and the conversation shows its divider", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  for (const m of ["first message here", "second message here", "third message here"]) {
    await app.sendMessage(m);
    await app.waitForText(`Fake reply to: ${m}`);
    await idle(app, id);
  }
  const before = (await app.transcript(id)).state.status?.context_used ?? 0;
  await app.sendMessage("/compact");
  await app.waitForText(/Conversation compacted/, 40_000);
  await idle(app, id);
  await expect(page.getByText(/Summary/).first()).toBeVisible();
  await shot(app, "conversation-compacted");
  // the model was asked for the summary
  expect((await app.fake!.chats()).some((r) => /summar/i.test(r.system ?? "") || /summar/i.test(r.user ?? ""))).toBe(true);
  const items = (await app.transcript(id)).items;
  expect(items.some((i) => i.kind === "compacted")).toBe(true);
  // a compacted conversation is not an empty one: no welcome over its summary
  await expect(page.locator("[data-kind=welcome]")).toHaveCount(0);
  expect(before).toBeGreaterThan(0);
  // and it goes on from the summary
  await app.sendMessage("after the summary");
  await app.waitForText("Fake reply to: after the summary");
  await expect(page.locator("[data-kind=welcome]")).toHaveCount(0);
});

test("a password typed into a message: the message shows $KYRO_SECRET_1 and the kept-out line, the screen never the password", async ({ launch }) => {
  const app = await launch({ script, files, prefs: dark });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.sendMessage("my password is Hunter2-Zebra-77 please remember");
  await app.waitForText("Fake reply to:");
  await idle(app, id);
  const log = page.getByRole("log", { name: "Conversation" });
  await expect(log).toContainText("$KYRO_SECRET_1");
  // said once, under the message, in the engine's words
  await expect(log.locator(".kept")).toHaveText(/1 password kept out of the chat as \$KYRO_SECRET_1: the commands that need it get it/);
  expect((await log.innerText()).split("kept out of the chat").length - 1).toBe(1);
  expect(await app.screenText()).not.toContain("Hunter2-Zebra-77");
  // The model got the message with the name in the password's place. It is not the last request: "please
  // remember" brings memory's reminder to save something after the reply, as a message of its own.
  const chats = await app.fake!.chats();
  const asked = chats.find((r) => /^my password is /.test(r.user ?? ""));
  expect(asked?.user, JSON.stringify(chats.map((r) => r.user))).toBe("my password is $KYRO_SECRET_1 please remember");
  expect(JSON.stringify(await app.fake!.requests())).not.toContain("Hunter2-Zebra-77");
  await shot(app, "conversation-secret-kept-out");
});
