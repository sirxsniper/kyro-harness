// What the live specs (live-*.spec.ts) share: the live server they talk
// to (from the environment, so they run against any model), a recording
// pass-through proxy in front of it (what the app asked the model, what
// came back, never a header and so never a key), the app launched on it
// with the run's safety settings, turns answered from the window, and the
// screenshots and results each scenario leaves for the report.
//
// Environment (scripts/live.ps1 sets it):
//   KD_LIVE_MODEL     the model id (the suite is skipped without it)
//   KD_LIVE_BASE      the server's OpenAI address (http://127.0.0.1:8090/v1)
//   KD_LIVE_KEY_ENV   the variable holding its key (KC_LIVE_KEY); the
//                     server is saved with key_env, the key never written
//   KD_LIVE_VISION    1 when the model takes pictures
//   KD_LIVE_SHOTS     where the screenshots go
//   KD_LIVE_OUT       where live-results-<model>.json goes (the run folder)

import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import http from "node:http";
import { join } from "node:path";
import { deflateSync } from "node:zlib";
import type { Locator, Page } from "@playwright/test";
import { expect, type App, type LaunchOptions } from "../../lib/fixtures.ts";
import { freePort, runDir, sleep } from "../../lib/env.ts";

export const live = {
  model: process.env.KD_LIVE_MODEL ?? "",
  base: (process.env.KD_LIVE_BASE || "http://127.0.0.1:8090/v1").replace(/\/+$/, ""),
  keyEnv: process.env.KD_LIVE_KEY_ENV || "KC_LIVE_KEY",
  vision: process.env.KD_LIVE_VISION === "1",
  get shots(): string {
    return process.env.KD_LIVE_SHOTS || join(runDir(), "shots", this.model.toLowerCase());
  },
  get out(): string {
    return process.env.KD_LIVE_OUT || runDir();
  },
};

/** The ports the owner's own servers use, kept off by every command the sessions run. */
export const reservedPorts = [8080, "8090-8092", 8888, 18080];

/** A screenshot of the window, named <model>-<step>.png in the live shots folder. */
export async function shot(app: App, step: string): Promise<string> {
  mkdirSync(live.shots, { recursive: true });
  const p = join(live.shots, `${live.model.toLowerCase()}-${step}.png`);
  // a popover's 140 ms pop-in caught half way shows what is under it: wait for the finite animations
  await app.page
    .waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running" || a.effect?.getComputedTiming().endTime === Infinity), undefined, { timeout: 1500 })
    .catch(() => undefined);
  await app.page.screenshot({ path: p });
  return p;
}

/** A line for the scenario's record (the report reads them). */
export function note(info: { annotations: { type: string; description?: string }[] }, text: string): void {
  info.annotations.push({ type: "note", description: text });
  console.log(`  · ${text}`);
}

/** Merges one scenario's outcome into live-results-<model>.json. */
export function record(id: string, r: Record<string, unknown>): void {
  mkdirSync(live.out, { recursive: true });
  const p = join(live.out, `live-results-${live.model.toLowerCase()}.json`);
  let all: Record<string, unknown> = {};
  try {
    all = JSON.parse(readFileSync(p, "utf8"));
  } catch {
    /* the first */
  }
  all[id] = { ...r, at: new Date().toISOString() };
  writeFileSync(p, JSON.stringify(all, null, 2) + "\n");
}

// ---------------------------------------------------------------------------
// The recording proxy

/** One request the app sent, as the proxy saw it (no headers are kept). */
export interface LiveRequest {
  n: number;
  at: number;
  method: string;
  path: string;
  model?: string;
  stream?: boolean;
  effort?: string;
  /** Sampling fields the request carried (temperature, top_p, top_k, min_p, penalties, seed). */
  sampling: Record<string, unknown>;
  /** Every top-level field of the body. */
  keys: string[];
  maxTokens?: number;
  tools: string[];
  messages: number;
  lastRole?: string;
  /** The newest user message's text and pictures. */
  user?: string;
  /** The system message's text (the start of the prompt: # Skills, # Memory …), and the hash of it with the tools:
   * the prefix a server caches, the same while nothing in the start changed. */
  system?: string;
  prefix?: string;
  /** Every user message's text, oldest first (what a recall note added rides there, never in system). */
  users?: string[];
  images: number;
  status?: number;
  outcome: "open" | "done" | "aborted" | "error";
  firstTokenAt?: number;
  endAt?: number;
  finish?: string;
  usage?: { prompt_tokens?: number; completion_tokens?: number; [k: string]: unknown };
  /** Characters of reply, thinking, and raw tool-call markup seen in the content. */
  text: number;
  reasoning: number;
  textHead: string;
  toolCalls: string[];
  /** GET /models: each row's id, context, whether it is loaded and the reasoning levels it lists. */
  models?: { id: string; context?: number; loaded?: boolean; efforts?: string[] }[];
}

const samplingKeys = ["temperature", "top_p", "top_k", "min_p", "presence_penalty", "frequency_penalty", "repetition_penalty", "repeat_penalty", "seed", "typical_p"];

/**
 * A pass-through proxy on a free port in front of the live server: every
 * request goes on as it came (its Authorization header included, never
 * kept), every answer streams back as it comes, and a client that leaves
 * ends the server's request too.
 */
export class LiveProxy {
  private server!: http.Server;
  private target: URL;
  private log: LiveRequest[] = [];
  url = "";

  private constructor(target: string) {
    this.target = new URL(target);
  }

  static async start(target = live.base): Promise<LiveProxy> {
    const p = new LiveProxy(target);
    const port = await freePort();
    p.server = http.createServer((req, res) => p.handle(req, res));
    await new Promise<void>((r) => p.server.listen(port, "127.0.0.1", () => r()));
    p.url = `http://127.0.0.1:${port}${p.target.pathname.replace(/\/+$/, "")}`;
    return p;
  }

  /** Every request so far. */
  requests(): LiveRequest[] {
    return this.log;
  }

  /** The chat requests so far (after n, if given). */
  chats(after = 0): LiveRequest[] {
    return this.log.filter((r) => r.n > after && r.method === "POST" && /chat\/completions$/.test(r.path));
  }

  /** The number of the newest request. */
  get last(): number {
    return this.log.length;
  }

  async stop(): Promise<void> {
    this.server.closeAllConnections?.();
    await new Promise<void>((r) => this.server.close(() => r()));
  }

  private handle(req: http.IncomingMessage, res: http.ServerResponse): void {
    const chunks: Buffer[] = [];
    req.on("data", (c) => chunks.push(c));
    req.on("end", () => {
      const body = Buffer.concat(chunks);
      const rec: LiveRequest = { n: this.log.length + 1, at: Date.now(), method: req.method ?? "GET", path: (req.url ?? "").split("?")[0], sampling: {}, keys: [], tools: [], messages: 0, images: 0, outcome: "open", text: 0, reasoning: 0, textHead: "", toolCalls: [] };
      this.log.push(rec);
      if (body.length && /json/i.test(String(req.headers["content-type"] ?? ""))) {
        try {
          readRequest(rec, JSON.parse(body.toString("utf8")));
        } catch {
          /* not JSON */
        }
      }
      const headers: http.OutgoingHttpHeaders = { ...req.headers, host: this.target.host };
      delete headers["accept-encoding"]; // plain answers, to read them as they pass
      const up = http.request({ protocol: this.target.protocol, hostname: this.target.hostname, port: this.target.port, method: req.method, path: req.url, headers }, (ur) => {
        rec.status = ur.statusCode;
        res.writeHead(ur.statusCode ?? 502, ur.headers);
        const sse = new SSEReader(rec);
        const whole: Buffer[] = [];
        const streamed = /event-stream/i.test(String(ur.headers["content-type"] ?? ""));
        ur.on("data", (c: Buffer) => {
          res.write(c);
          if (streamed) sse.push(c.toString("utf8"));
          else if (whole.length < 4096) whole.push(c);
        });
        ur.on("end", () => {
          if (!streamed) readWhole(rec, Buffer.concat(whole).toString("utf8"));
          if (rec.outcome === "open") rec.outcome = (ur.statusCode ?? 500) < 400 ? "done" : "error";
          rec.endAt = Date.now();
          res.end();
        });
        ur.on("error", () => {
          if (rec.outcome === "open") rec.outcome = "aborted";
          rec.endAt = Date.now();
          res.destroy();
        });
      });
      up.on("error", () => {
        if (rec.outcome === "open") rec.outcome = "error";
        rec.endAt = Date.now();
        if (!res.headersSent) res.writeHead(502);
        res.end();
      });
      // The app left (Stop, a quit): the server's request ends with it.
      res.on("close", () => {
        if (!res.writableFinished) {
          if (rec.outcome === "open") rec.outcome = "aborted";
          rec.endAt = rec.endAt ?? Date.now();
          up.destroy();
        }
      });
      up.end(body);
    });
  }
}

function textOf(content: unknown): { text: string; images: number } {
  if (typeof content === "string") return { text: content, images: 0 };
  let text = "";
  let images = 0;
  if (Array.isArray(content)) {
    for (const p of content) {
      if (p?.type === "text" && typeof p.text === "string") text += (text ? "\n" : "") + p.text;
      if (p?.type === "image_url" || p?.type === "input_image" || p?.type === "image") images++;
    }
  }
  return { text, images };
}

function readRequest(rec: LiveRequest, b: any): void {
  rec.keys = Object.keys(b ?? {}).sort();
  rec.model = b.model;
  rec.stream = b.stream;
  rec.effort = b.reasoning_effort ?? b.reasoning?.effort;
  for (const k of samplingKeys) if (b[k] !== undefined) rec.sampling[k] = b[k];
  rec.maxTokens = b.max_completion_tokens ?? b.max_tokens;
  rec.tools = (b.tools ?? []).map((t: any) => t?.function?.name ?? t?.name ?? "?");
  const msgs: any[] = b.messages ?? [];
  rec.messages = msgs.length;
  rec.lastRole = msgs.at(-1)?.role;
  const u = msgs.findLast((m) => m?.role === "user");
  if (u) {
    const t = textOf(u.content);
    rec.user = t.text.slice(0, 4000);
    rec.images = t.images;
  }
  const sys = msgs.find((m) => m?.role === "system");
  rec.system = sys ? textOf(sys.content).text : "";
  rec.prefix = createHash("sha256")
    .update(rec.system + "\u0000" + JSON.stringify(b.tools ?? []))
    .digest("hex");
  rec.users = msgs.filter((m) => m?.role === "user").map((m) => textOf(m.content).text.slice(0, 8000));
}

function readWhole(rec: LiveRequest, text: string): void {
  try {
    const j = JSON.parse(text);
    if (Array.isArray(j?.data) && /models$/.test(rec.path)) {
      rec.models = j.data.map((m: any) => ({ id: m.id, context: m.context_length ?? m.max_model_len, loaded: m.status?.value ? m.status.value === "loaded" : m.loaded, efforts: m.reasoning?.supported_efforts ?? m.supported_reasoning_efforts }));
    }
    const c = j?.choices?.[0];
    if (c) {
      const msg = c.message ?? {};
      rec.text = String(msg.content ?? "").length;
      rec.textHead = String(msg.content ?? "").slice(0, 2000);
      rec.reasoning = String(msg.reasoning_content ?? msg.reasoning ?? "").length;
      rec.toolCalls = (msg.tool_calls ?? []).map((t: any) => t?.function?.name ?? "?");
      rec.finish = c.finish_reason;
    }
    if (j?.usage) rec.usage = j.usage;
  } catch {
    /* not JSON, or cut at 4096 chunks */
  }
}

/** Reads an OpenAI stream as it passes: reply and thinking sizes, tool calls, the finish and the usage. */
class SSEReader {
  private buf = "";
  constructor(private rec: LiveRequest) {}
  push(s: string): void {
    this.buf += s;
    let i: number;
    while ((i = this.buf.indexOf("\n")) >= 0) {
      const line = this.buf.slice(0, i).trim();
      this.buf = this.buf.slice(i + 1);
      if (!line.startsWith("data:")) continue;
      const data = line.slice(5).trim();
      if (data === "[DONE]") continue;
      try {
        this.event(JSON.parse(data));
      } catch {
        /* a keep-alive or a partial line */
      }
    }
  }
  private event(j: any): void {
    const r = this.rec;
    if (j?.usage) r.usage = j.usage;
    const c = j?.choices?.[0];
    if (!c) return;
    const d = c.delta ?? {};
    const content = typeof d.content === "string" ? d.content : "";
    const thought = typeof d.reasoning_content === "string" ? d.reasoning_content : typeof d.reasoning === "string" ? d.reasoning : "";
    if ((content || thought || d.tool_calls) && !r.firstTokenAt) r.firstTokenAt = Date.now();
    r.text += content.length;
    if (r.textHead.length < 2000) r.textHead += content.slice(0, 2000 - r.textHead.length);
    r.reasoning += thought.length;
    for (const t of d.tool_calls ?? []) if (t?.function?.name) r.toolCalls.push(t.function.name);
    if (c.finish_reason) r.finish = c.finish_reason;
  }
}

/** The tok/s of a finished streamed request: completion tokens over the time from its first token to its end. */
export function tokPerSec(r: LiveRequest): number | undefined {
  const n = r.usage?.completion_tokens;
  if (!n || !r.firstTokenAt || !r.endAt || r.endAt <= r.firstTokenAt) return undefined;
  return n / ((r.endAt - r.firstTokenAt) / 1000);
}

/** One line per chat request, for a note: model, effort, sampling, sizes, outcome. */
export function describeChat(r: LiveRequest): string {
  const s = Object.keys(r.sampling).length ? JSON.stringify(r.sampling) : "no sampling fields";
  const tps = tokPerSec(r);
  return `#${r.n} ${r.model} effort=${r.effort ?? "(none)"} ${s} max=${r.maxTokens ?? "(none)"} tools=${r.tools.length} msgs=${r.messages} images=${r.images} -> ${r.status} ${r.outcome} finish=${r.finish ?? "-"} reply=${r.text}c thinking=${r.reasoning}c calls=[${r.toolCalls.join(",")}] usage=${r.usage?.completion_tokens ?? "?"}${tps ? ` ${tps.toFixed(1)} tok/s` : ""}`;
}

// ---------------------------------------------------------------------------
// The app on the live server

/** The engine's settings for a session on the live server (through the proxy). */
export function liveSettings(proxy: LiveProxy, more: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    providers: [{ name: "live", kind: "openai", base_url: proxy.url, key_env: live.keyEnv, preset: "custom" }],
    model: { provider: "live", model: live.model },
    reserved_ports: reservedPorts,
    ...more,
  };
}

/** The window's prefs for the report's screens: dark, full motion, thinking folded. */
export const darkPrefs = { theme: "dark", motion: "full", thinking: "collapsed" };

/**
 * The live server's key variable, for the app's environment: the e2e library
 * leaves every variable that may hold a key out of the app's (appEnv drops
 * names like *_KEY), so a live launch passes this one on itself, and the
 * server saved with key_env finds it. Empty when the variable is not set.
 */
export function liveKeyEnv(): Record<string, string> {
  const v = process.env[live.keyEnv];
  return v ? { [live.keyEnv]: v } : {};
}

/** Launch options for an app on the live server through the proxy. */
export function onLive(proxy: LiveProxy, o: LaunchOptions & { more?: Record<string, unknown> } = {}): LaunchOptions {
  const { more, ...rest } = o;
  return { noServer: true, prefs: darkPrefs, ...rest, env: { ...liveKeyEnv(), ...(rest.env ?? {}) }, settings: liveSettings(proxy, { ...(more ?? {}), ...(rest.settings ?? {}) }) };
}

/** The session's status state (ready, idle, working, waiting …). */
export async function status(app: App, id: string): Promise<string> {
  return String((await app.transcript(id)).state.status?.state);
}

/** How many turns of the session have ended. */
export async function turnsEnded(app: App, id: string): Promise<number> {
  return (await app.transcript(id)).items.filter((it) => it.kind === "turn_end").length;
}

/** The docked card on screen, if any: its kind (permission, question, picker, field). */
export async function openCard(page: Page): Promise<{ kind: string; card: Locator } | undefined> {
  const c = page.locator("[data-kdp-prompt] [data-kdp]").first();
  if (!(await c.isVisible().catch(() => false))) return undefined;
  return { kind: (await c.getAttribute("data-kdp")) ?? "", card: c };
}

/** Waits until a card has settled (its chosen row or its field has the focus), as a user would see it ready. */
export async function settled(card: Locator): Promise<void> {
  await expect(card.locator('[role="radio"][aria-checked="true"], input, textarea').first()).toBeFocused({ timeout: 8000 }).catch(() => undefined);
  await sleep(400);
}

export interface Asked {
  kind: string;
  heading: string;
  tool?: string;
}

/**
 * Waits for the turn started after `before` turns to end with the session
 * idle, answering each card from the window: `answer` decides (it gets the
 * card and returns true when it answered); without it a permission gets
 * its first answer (Yes, once) and a question its chosen row. Returns the
 * cards asked on the way.
 */
export async function finishTurn(
  app: App,
  id: string,
  before: number,
  o: { ms?: number; answer?: (kind: string, card: Locator, heading: string) => Promise<boolean>; onCard?: (a: Asked) => Promise<void> } = {},
): Promise<Asked[]> {
  const page = app.page;
  const asked: Asked[] = [];
  const end = Date.now() + (o.ms ?? 10 * 60_000);
  let lastCard = "";
  for (;;) {
    const t = await app.transcript(id);
    const ended = t.items.filter((it) => it.kind === "turn_end").length;
    if (ended > before && /^(ready|idle)$/.test(String(t.state.status?.state))) {
      // Kyro may go on by itself (checks to prove, a goal, a job's result): done once it stays idle.
      await sleep(3000);
      const again = await app.transcript(id);
      if (again.items.filter((it) => it.kind === "turn_end").length === ended && /^(ready|idle)$/.test(String(again.state.status?.state))) {
        // Whatever the model wrote, no reply of the session shows a raw thought, a tool call or a template's tokens.
        for (const it of again.items) {
          if (it.kind !== "assistant_message") continue;
          const text = typeof it.fields.text === "string" ? it.fields.text : String(it.fields.text?.preview ?? "");
          expect(text, `a reply with raw markup: ${JSON.stringify(text.slice(0, 300))}`).not.toMatch(leaks);
        }
        return asked;
      }
      continue;
    }
    const c = await openCard(page);
    if (c) {
      const pid = (await c.card.locator("xpath=ancestor::*[@data-kdp-prompt]").getAttribute("data-kdp-prompt").catch(() => "")) ?? "";
      if (pid && pid !== lastCard) {
        lastCard = pid;
        await settled(c.card);
        const heading = ((await c.card.getByRole("heading").first().innerText().catch(() => "")) || "").replace(/\s+/g, " ").trim();
        const item = t.items.findLast((it) => it.id === pid);
        const a: Asked = { kind: c.kind, heading, tool: item?.fields?.tool };
        asked.push(a);
        await o.onCard?.(a);
        let done = false;
        if (o.answer) done = await o.answer(c.kind, c.card, heading);
        if (!done) {
          if (c.kind === "permission") await c.card.getByRole("radio").first().click();
          else if (c.kind === "question" || c.kind === "picker") await page.keyboard.press("Enter");
          else if (c.kind === "field") await page.keyboard.press("Escape");
        }
      }
    }
    if (Date.now() > end) throw new Error(`the turn did not end in ${Math.round((o.ms ?? 600_000) / 1000)} s (status ${t.state.status?.state}; cards ${asked.map((a) => a.heading).join(" / ")})`);
    await sleep(300);
  }
}

/** Sends a message from the message box and waits for its turn as finishTurn does. */
export async function turn(app: App, id: string, text: string, o: Parameters<typeof finishTurn>[3] = {}): Promise<Asked[]> {
  const before = await turnsEnded(app, id);
  await app.sendMessage(text);
  return await finishTurn(app, id, before, o);
}

/** The conversation's region. */
export function log(page: Page): Locator {
  return page.getByRole("log", { name: "Conversation" });
}

/** Markup a reply must never show: a raw thought, a tool call written as text (DeepSeek's DSML too), a chat template's tokens (DeepSeek's <｜…｜> too). */
export const leaks = /<\/?think>|<\/?tool_call>|<\|[a-z_]+\|>|\[TOOL_CALLS\]|\[\/?THINK\]|\[\/?INST\]|<\|im_(start|end)\|>|<\/?[｜|]DSML[｜|]|<｜[^｜\n]{1,40}｜>|<function=|"name"\s*:\s*"(write_file|run_shell_command|edit|read_file)"/;

/** A PNG of a white square with a red disc in it (size x size). */
export function redDiscPNG(size = 96): Buffer {
  const raw = Buffer.alloc((size * 3 + 1) * size);
  const c = size / 2;
  const r = size * 0.34;
  for (let y = 0; y < size; y++) {
    const row = y * (size * 3 + 1);
    raw[row] = 0;
    for (let x = 0; x < size; x++) {
      const inside = (x - c) ** 2 + (y - c) ** 2 <= r * r;
      const o = row + 1 + x * 3;
      raw[o] = inside ? 220 : 255;
      raw[o + 1] = inside ? 20 : 255;
      raw[o + 2] = inside ? 30 : 255;
    }
  }
  const crcTable = Array.from({ length: 256 }, (_, n) => {
    let k = n;
    for (let i = 0; i < 8; i++) k = k & 1 ? 0xedb88320 ^ (k >>> 1) : k >>> 1;
    return k >>> 0;
  });
  const crc = (b: Buffer) => {
    let x = 0xffffffff;
    for (const v of b) x = crcTable[(x ^ v) & 0xff] ^ (x >>> 8);
    return (x ^ 0xffffffff) >>> 0;
  };
  const chunk = (type: string, data: Buffer) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const td = Buffer.concat([Buffer.from(type, "ascii"), data]);
    const sum = Buffer.alloc(4);
    sum.writeUInt32BE(crc(td));
    return Buffer.concat([len, td, sum]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(size, 0);
  ihdr.writeUInt32BE(size, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 2; // RGB
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk("IHDR", ihdr), chunk("IDAT", deflateSync(raw)), chunk("IEND", Buffer.alloc(0))]);
}
