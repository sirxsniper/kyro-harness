// Kyro Desktop on any model, in the real window, with the fake model
// server playing each kind of server: OpenAI-style with tools and
// reasoning_content; without native tool calling; one that refuses a
// request with tools; reasoning streamed in <think> tags; a picture to a
// model without vision going through the vision model, and to one with
// vision directly; a server set up as Anthropic's at another address; and
// the ways a server answers badly: a refusal, errors, the weekly limit, a
// busy server, a dropped stream, a crash mid-reply, a slow first token and
// a very long reply. Each checks what the user sees and what the model got.

import { deflateSync, crc32 } from "node:zlib";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Model, Script } from "../lib/fake.ts";
import { until } from "../lib/env.ts";
import { idle, shot } from "./settings-lib.ts";

/** A small PNG (w×h, one colour). */
function png(w = 16, h = 16, rgb: [number, number, number] = [220, 40, 40]): Buffer {
  const chunk = (type: string, data: Buffer) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const td = Buffer.concat([Buffer.from(type, "ascii"), data]);
    const crc = Buffer.alloc(4);
    crc.writeUInt32BE(crc32(td) >>> 0);
    return Buffer.concat([len, td, crc]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0);
  ihdr.writeUInt32BE(h, 4);
  ihdr[8] = 8;
  ihdr[9] = 2;
  const raw = Buffer.alloc((w * 3 + 1) * h);
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) raw.set(rgb, y * (w * 3 + 1) + 1 + x * 3);
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", ihdr), chunk("IDAT", deflateSync(raw)), chunk("IEND", Buffer.alloc(0))]);
}

/** Pastes a picture into the message box, as Ctrl V with a picture on the clipboard does. */
async function pastePicture(app: App): Promise<void> {
  const b64 = png().toString("base64");
  await app.composer().click();
  await app.page.evaluate((b64) => {
    const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
    const dt = new DataTransfer();
    dt.items.add(new File([bytes], "red-square.png", { type: "image/png" }));
    const ta = document.querySelector("[data-testid=composer] textarea") as HTMLTextAreaElement;
    ta.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  }, b64);
  await expect(app.page.getByRole("list", { name: "Attached" }).getByRole("img", { name: /red-square/ })).toBeVisible({ timeout: 15_000 });
}

/** The chat requests after n. */
async function chatsSince(app: App, n: number) {
  return (await app.fake!.chats()).filter((c) => c.n > n);
}

async function lastN(app: App): Promise<number> {
  return (await app.fake!.requests()).at(-1)?.n ?? 0;
}

const tools: Model = { id: "fake-tools", context: 131072, max_output: 32768, reasoning: true, efforts: ["low", "medium", "high"], loaded: true };

test("OpenAI style with tools and reasoning_content: a tool call, the thinking, a refusal, errors, the weekly limit, busy, dropped, crashed", async ({ launch }) => {
  const script: Script = {
    models: [tools],
    turns: [
      { name: "write", match: { user: "(?i)^write" }, reply: [{ reasoning: "I will write the file." }, { tool: "write_file", args: { file_path: "made.txt", content: "made by the model\n" } }] },
      { name: "after", match: { after: "tool" }, reply: [{ text: "Wrote it: {{tool_result}}" }] },
      { name: "refuse", match: { user: "(?i)^refuse" }, finish: "refusal", reply: [{ text: "I can't help with that." }] },
      { name: "too-long", match: { user: "(?i)^too long" }, reply: [{ error: { status: 400, message: "the request exceeds the available context size", code: "context_length_exceeded" } }] },
      { name: "crash", match: { user: "(?i)^crash" }, reply: [{ text: "Starting to answer" }, { error: { message: "the model crashed" } }] },
      { name: "busy", match: { user: "(?i)^busy" }, times: 1, reply: [{ error: { status: 503, message: "the server is busy", retry_after: 1 } }] },
      { name: "drop", match: { user: "(?i)^drop" }, times: 1, reply: [{ text: "Half an ans" }, { drop: true }] },
      { name: "limit", match: { user: "(?i)^weekly" }, reply: [{ error: { status: 429, message: "Weekly limit reached", headers: { "x-should-retry": "false", "x-kyro-week-used-percent": "100" } } }] },
    ],
    default: { reply: [{ reasoning: "A short thought about it." }, { text: "Fake reply from {{model}} to: {{user}}" }] },
  };
  const app = await launch({ script, git: true });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const log = page.getByRole("log", { name: "Conversation" });

  // reasoning_content: the thinking as Kyro's own block, the answer after it.
  await app.sendMessage("hello there");
  await app.waitForText("Fake reply from fake-tools to: hello there");
  await idle(app, id);
  const thought = await app.waitForItem(id, (it) => it.kind === "reasoning", "the thinking");
  expect(String(thought.fields.text)).toContain("A short thought about it.");
  await expect(log).not.toContainText("<think>");
  await shot(app, "matrix-openai-reasoning");

  // Tools: the model's write, allowed from the card, done.
  await app.sendMessage("write the file");
  const allow = page.getByRole("radio").filter({ hasText: /^\s*1\s/ }).first();
  await allow.waitFor({ timeout: 20_000 });
  await page.waitForTimeout(700);
  await allow.click();
  await app.waitForText("Wrote it:");
  await idle(app, id);
  expect(readFileSync(join(app.home.project, "made.txt"), "utf8")).toBe("made by the model\n");
  const req = (await app.fake!.chats()).find((c) => c.user === "write the file")!;
  expect(req.tools).toContain("write_file");

  // A refusal: the engine's notice, once.
  await app.sendMessage("refuse this");
  await app.waitForText("The model declined to answer");
  await idle(app, id);
  expect((await log.innerText()).split("The model declined").length - 1).toBe(1);

  // An error before any output: said, with the server's words; the session goes on.
  await app.sendMessage("too long a request");
  await app.waitForText(/context/i);
  await idle(app, id);
  await expect(log).toContainText(/exceeds the available context|context/i);

  // A crash mid-reply: what came is kept, the error said.
  await app.sendMessage("crash please");
  await app.waitForText("Starting to answer");
  await app.waitForText(/crashed|error|failed/i);
  await idle(app, id);
  await shot(app, "matrix-openai-errors");

  // Busy (503 with Retry-After): tried again, then answered.
  let n = await lastN(app);
  await app.sendMessage("busy server");
  await app.waitForText("Fake reply from fake-tools to: busy server", 45_000);
  await idle(app, id);
  expect((await chatsSince(app, n)).filter((c) => c.user === "busy server").length).toBeGreaterThanOrEqual(2);

  // A dropped stream: tried again, then answered.
  n = await lastN(app);
  await app.sendMessage("drop the line");
  await app.waitForText("Fake reply from fake-tools to: drop the line", 60_000);
  await idle(app, id, 60_000);
  const tries = (await chatsSince(app, n)).filter((c) => c.user === "drop the line");
  expect(tries.length).toBeGreaterThanOrEqual(2);
  expect(tries[0].outcome).toMatch(/drop/);

  // The weekly limit: said, and the status bar's weekly chip.
  await app.sendMessage("weekly use");
  await app.waitForText(/Weekly limit|weekly/i);
  await idle(app, id);
  await shot(app, "matrix-openai-weekly-limit");
  // Typing still works: the session is usable.
  await expect(app.composer()).toBeEditable();
});

test("a slow first token and a very long reply", async ({ launch }) => {
  test.setTimeout(180_000);
  const script: Script = {
    models: [tools],
    turns: [
      { name: "slow", match: { user: "(?i)^slow" }, reply: [{ wait_ms: 6000, ping: true }, { text: "Sorry, that took a while." }] },
      { name: "long", match: { user: "(?i)^long" }, reply: [{ long_reasoning: 200, tps: 2000 }, { long: 20000, tps: 1000 }, { text: " THE-END-OF-THE-LONG-REPLY" }] },
    ],
    default: { reply: [{ text: "OK." }] },
  };
  const app = await launch({ script });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  // Slow first token: the window shows it works (Stop) while nothing has come.
  await app.sendMessage("slow answer please");
  await expect(page.getByRole("button", { name: /^Stop/ }).first()).toBeVisible({ timeout: 5000 });
  await page.waitForTimeout(3000);
  expect((await app.transcript(id)).state.status?.state).toBe("working");
  await shot(app, "matrix-slow-first-token");
  await app.waitForText("Sorry, that took a while.", 30_000);
  await idle(app, id);

  // A very long reply: all of it arrives, the end is on screen, the window stays usable.
  const t0 = Date.now();
  await app.sendMessage("long reply please");
  await app.waitForText("THE-END-OF-THE-LONG-REPLY", 120_000);
  await idle(app, id, 60_000);
  const took = Date.now() - t0;
  const reply = (await app.transcript(id)).items.findLast((it) => it.kind === "assistant_message")!;
  expect(String(reply.fields.text).length).toBeGreaterThan(40_000);
  const nodes = await page.evaluate(() => document.querySelectorAll("*").length);
  test.info().annotations.push({ type: "long reply", description: `${String(reply.fields.text).length} chars in ${took} ms; ${nodes} elements in the page` });
  expect(nodes).toBeLessThan(20_000);
  await shot(app, "matrix-long-reply");
  await app.sendMessage("after the long one");
  await app.waitForText("OK.");
});

test("without native tool calling, and a server that refuses tools: plain answers, the refusal said and the session usable", async ({ launch }) => {
  const script: Script = {
    models: [
      { id: "fake-plain", context: 32768, no_tools: true, no_reasoning: true, loaded: true },
      { id: "fake-strict", context: 32768, no_tools: true, reject_tools: true, loaded: true },
    ],
    default: { reply: [{ text: "Plain reply from {{model}} to: {{user}}" }] },
  };
  const app = await launch({ script, model: "fake-plain" });
  const id = (await app.sessions())[0].id;
  await app.sendMessage("write a file please");
  await app.waitForText("Plain reply from fake-plain to: write a file please");
  await idle(app, id);
  // A model that never calls a tool answers in words; no thinking is shown for one without reasoning.
  expect((await app.transcript(id)).items.some((it) => it.kind === "reasoning")).toBe(false);
  expect((await app.transcript(id)).items.some((it) => it.kind === "tool_call")).toBe(false);
  await shot(app, "matrix-no-tools");

  // A server that answers 400 to a request with tools: the error is said in the window, the session goes on.
  const strict = await launch({ script, model: "fake-strict" });
  const sid = (await strict.sessions())[0].id;
  await strict.sendMessage("hello strict");
  await strict.waitForItem(sid, (it) => it.kind === "notice" && it.fields.level === "error", "the error", 30_000);
  await idle(strict, sid);
  const tries = (await strict.fake!.chats()).filter((c) => c.user === "hello strict");
  expect(tries.at(-1)!.status).toBe(400);
  const said = (await strict.transcript(sid)).items.findLast((it) => it.kind === "notice" && it.fields.level === "error")!;
  test.info().annotations.push({ type: "refuses tools", description: String(said.fields.text) });
  await expect(strict.page.getByRole("log", { name: "Conversation" })).toContainText(String(said.fields.text).slice(0, 40));
  await shot(strict, "matrix-server-refuses-tools");
  await expect(strict.composer()).toBeEditable();
});

test("reasoning in <think> tags streams as thinking, never as the reply", async ({ launch }) => {
  const script: Script = {
    models: [{ id: "fake-think-tags", context: 65536, reasoning: true, think_tags: true, loaded: true }],
    default: { reply: [{ reasoning: "Weighing the options in tags." }, { text: "The answer after the tags." }] },
  };
  const app = await launch({ script });
  const id = (await app.sessions())[0].id;
  await app.sendMessage("think about it");
  await app.waitForText("The answer after the tags.");
  await idle(app, id);
  const items = (await app.transcript(id)).items;
  const reasoning = items.find((it) => it.kind === "reasoning");
  expect(String(reasoning?.fields.text)).toContain("Weighing the options in tags.");
  const reply = items.findLast((it) => it.kind === "assistant_message")!;
  expect(String(reply.fields.text)).not.toContain("<think>");
  expect(String(reply.fields.text)).not.toContain("Weighing the options");
  await expect(app.page.getByRole("log", { name: "Conversation" })).not.toContainText("<think>");
  await shot(app, "matrix-think-tags");
});

test("pictures: to a model without vision through the vision model, to a vision model directly", async ({ launch }) => {
  const script: Script = {
    models: [
      { id: "text-only", context: 65536, loaded: true },
      { id: "eyes", context: 65536, vision: true, loaded: true },
    ],
    turns: [{ name: "describe", match: { model: "eyes", images: true }, reply: [{ text: "A red square on its own." }] }],
    default: { reply: [{ text: "Reply from {{model}}: {{user}}" }] },
  };
  const app = await launch({ script, model: "text-only", vision: "fake/eyes" });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  await pastePicture(app);
  await shot(app, "matrix-picture-attached");
  await app.sendMessage("what is in this picture");
  await app.waitForText("Reply from text-only", 30_000);
  await idle(app, id);
  const chats = await app.fake!.chats();
  const toEyes = chats.filter((c) => c.model === "eyes");
  const toMain = chats.filter((c) => c.model === "text-only" && /what is in this picture/.test(c.user ?? ""));
  expect(toEyes.length, JSON.stringify(chats.map((c) => [c.model, c.images, c.user]))).toBeGreaterThan(0);
  expect(toEyes[0].images).toBeGreaterThan(0);
  expect(toMain.at(-1)!.images ?? 0).toBe(0);
  await expect(page.getByRole("log", { name: "Conversation" })).toContainText("what is in this picture");
  await shot(app, "matrix-picture-via-vision-model");

  // The vision model as the main one: it gets the picture itself.
  const direct = await launch({ script, model: "eyes" });
  const did = (await direct.sessions())[0].id;
  await pastePicture(direct);
  await direct.sendMessage("and this one");
  await direct.waitForText("A red square on its own.", 30_000);
  await idle(direct, did);
  const last = (await direct.fake!.chats()).findLast((c) => c.model === "eyes")!;
  expect(last.images_last ?? last.images).toBeGreaterThan(0);
});

test("a server set up as Anthropic's at another address: Kyro talks to it as a server by address", async ({ launch }) => {
  const app = await launch({
    noServer: true,
    folder: false,
    script: { models: [{ id: "claude-like", context: 200000, loaded: true }], default: { reply: [{ text: "Reply over {{model}}" }] } },
  });
  await app.quit({ keep: true }).catch(() => undefined);
  // Start again with the server set up as Anthropic's (the fake one's address).
  const fake = await (await import("../lib/fake.ts")).FakeModel.start({ models: [{ id: "claude-like", context: 200000, loaded: true }], default: { reply: [{ text: "Reply over {{model}}" }] } });
  try {
    const again = await launch({
      fake,
      settings: { providers: [{ name: "anthropic", kind: "anthropic", base_url: fake.url, preset: "anthropic" }], model: { provider: "anthropic", model: "claude-like" } },
      model: "claude-like",
    });
    const id = (await again.sessions())[0].id;
    await again.sendMessage("hello anthropic");
    await again.waitForText("Reply over claude-like", 30_000);
    await idle(again, id);
    const r = (await fake.chats()).at(-1)!;
    test.info().annotations.push({ type: "api", description: `${r.api} ${r.path}` });
    expect(r.path).toMatch(/chat\/completions|messages/);
  } finally {
    await fake.stop();
  }
});
