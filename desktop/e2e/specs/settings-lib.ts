// Shared by the settings specs (settings-app-*.spec.ts): the Settings page
// in the real window, the files a change writes, screenshots of each
// feature, the backend's system calls stubbed (a folder picker, Explorer,
// the browser: never opened on the tester's screen), an editor that only
// records what it was asked to open, a fake Kyro console (device sign-in,
// its models with the console's switches, remote control's socket) and a
// fake release feed for the updater.

import { createHash, randomBytes } from "node:crypto";
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import type { Socket } from "node:net";
import { join } from "node:path";
import { Readable } from "node:stream";
import type { Locator, Page } from "@playwright/test";
import { expect, type App } from "../lib/fixtures.ts";
import { until } from "../lib/env.ts";

/** Where each feature's screenshot goes ($KD_SETTINGS_SHOTS, else the run's folder). */
export const shotsDir = process.env.KD_SETTINGS_SHOTS || join(process.env.KD_RUN_DIR || ".", "settings-shots");

/** A screenshot of the window as it is, named for the feature. */
export async function shot(app: App, name: string): Promise<void> {
  mkdirSync(shotsDir, { recursive: true });
  await drawn(app.page);
  await app.page.screenshot({ path: join(shotsDir, name + ".png") });
}

/**
 * Waits (2 s at most) until no animation that ends is still running, so a
 * dialog fading in is drawn whole, not see-through; one that never ends (a
 * spinner) does not hold it.
 */
async function drawn(page: Page): Promise<void> {
  await page
    .waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running" || a.effect?.getComputedTiming().endTime === Infinity), undefined, { timeout: 2_000 })
    .catch(() => undefined);
}

/** A JSON file, or undefined while it is not there (or half written). */
export function readJSON<T = any>(path: string): T | undefined {
  try {
    return JSON.parse(readFileSync(path, "utf8")) as T;
  } catch {
    return undefined;
  }
}

/** The engine's settings.json in the app's home. */
export const settingsFile = (app: App) => join(app.home.dir, "settings.json");
/** The window's own prefs. */
export const prefsFile = (app: App) => join(app.home.dir, "desktop", "prefs.json");

/** Waits until the engine's settings.json holds what pred wants. */
export async function waitSettings(app: App, pred: (s: any) => boolean, what = "settings.json changed", ms = 20_000): Promise<any> {
  return await until(what, () => {
    const s = readJSON(settingsFile(app));
    return s && pred(s) ? s : undefined;
  }, ms, 100);
}

/** Waits until the window's prefs.json holds what pred wants. */
export async function waitPrefs(app: App, pred: (p: any) => boolean, what = "prefs.json changed", ms = 20_000): Promise<any> {
  return await until(what, () => {
    const p = readJSON(prefsFile(app));
    return p && pred(p) ? p : undefined;
  }, ms, 100);
}

/** The Settings page's section (its <section>). */
export function section(page: Page, id: string): Locator {
  return page.locator(`section#set-${id}`);
}

/** Opens Settings (Ctrl ,) and jumps to a section by its nav entry; returns the section. */
export async function openSettings(app: App, id?: string, title?: string): Promise<Locator> {
  const page = app.page;
  if (!(await page.locator("[data-testid=settings]").isVisible().catch(() => false))) {
    await page.locator("body").click({ position: { x: 5, y: 300 } }).catch(() => undefined);
    await page.keyboard.press("Control+,");
    await expect(page.locator("[data-testid=settings]")).toBeVisible();
  }
  if (!id) return page.locator("[data-testid=settings]");
  const nav = page.getByRole("navigation", { name: "Settings sections" });
  await nav.locator(`a[href="#set-${id}"]`).click();
  const sec = section(page, id);
  await expect(sec.getByRole("heading", { level: 2 })).toBeVisible();
  if (title) await expect(sec.getByRole("heading", { level: 2 })).toHaveText(title);
  return sec;
}

/** The settings row (its .row) whose label is text. */
export function row(scope: Locator, label: string | RegExp): Locator {
  return scope.locator(".row").filter({ has: scope.page().locator(".row-label", { hasText: label }) }).first();
}

/** A row's "Saved" (or what went wrong) beside its control. */
export async function said(scope: Locator, label: string | RegExp, text: string | RegExp = "Saved"): Promise<void> {
  await expect(row(scope, label).getByRole("status")).toContainText(text, { timeout: 20_000 });
}

/** The dialog the engine's box opened in Settings (the topmost dialog). */
export function dialog(page: Page): Locator {
  return page.getByRole("dialog").last();
}

/** Picks an option of the engine's picker dialog by its label. */
export async function pickInDialog(page: Page, label: string | RegExp): Promise<void> {
  const d = dialog(page);
  await expect(d).toBeVisible();
  await d.locator("button.opt").filter({ has: page.locator(".opt-label", { hasText: label }) }).first().click();
}

/** Waits until the session is idle (no turn, no card). */
export async function idle(app: App, id: string, ms = 30_000): Promise<void> {
  await expect.poll(async () => String((await app.transcript(id)).state.status?.state), { timeout: ms }).toMatch(/^(ready|idle)$/);
}

/**
 * Stubs some of the backend's methods in the page (the folder picker,
 * Explorer, the browser): each call is recorded and answered with the
 * value given, never reaching the system. Calls made before are not seen.
 */
export async function stub(app: App, answers: Record<string, unknown>): Promise<void> {
  await app.page.evaluate((answers) => {
    const w = window as any;
    w.__kdStub = w.__kdStub ?? { calls: [], answers: {} };
    Object.assign(w.__kdStub.answers, answers);
    if (w.__kdStubbed) return;
    w.__kdStubbed = true;
    const real = window.fetch;
    window.fetch = async (u: any, o: any) => {
      if (o && typeof o.body === "string" && o.body.includes('"methodName"')) {
        try {
          const b = JSON.parse(o.body);
          const name = String(b?.args?.methodName ?? "").split(".").pop() ?? "";
          if (name in w.__kdStub.answers) {
            w.__kdStub.calls.push({ method: name, args: b.args.args });
            return new Response(JSON.stringify(w.__kdStub.answers[name]), { status: 200, headers: { "content-type": "application/json" } });
          }
        } catch {
          /* not a backend call */
        }
      }
      return real(u, o);
    };
  }, answers);
}

/** The stubbed calls made so far (of one method). */
export async function stubCalls(app: App, method?: string): Promise<{ method: string; args: any[] }[]> {
  return await app.page.evaluate((m) => ((window as any).__kdStub?.calls ?? []).filter((c: any) => !m || c.method === m), method);
}

/**
 * An editor that only writes down what it was asked to open: the window's
 * editor pref, or $VISUAL for "write in your editor" (it may also add a
 * line to the file, as a user would). Returns the pref's command and the
 * log's path.
 */
export function recordingEditor(dir: string, append = ""): { command: string; log: string; script: string } {
  mkdirSync(dir, { recursive: true });
  const log = join(dir, "editor.log");
  const script = join(dir, "editor.mjs");
  writeFileSync(
    script,
    `import { appendFileSync } from "node:fs";\n` +
      `const [file, line] = process.argv.slice(2);\n` +
      `appendFileSync(${JSON.stringify(log)}, JSON.stringify({ file, line }) + "\\n");\n` +
      (append ? `appendFileSync(file, ${JSON.stringify(append)});\n` : ""),
  );
  return { command: `"${process.execPath}" "${script}" "{file}" {line}`, log, script };
}

/** The files the recording editor was asked to open. */
export function editorOpened(log: string): { file: string; line?: string }[] {
  if (!existsSync(log)) return [];
  return readFileSync(log, "utf8")
    .split("\n")
    .filter(Boolean)
    .map((l) => JSON.parse(l));
}

// ---- a fake Kyro console

export interface ConsoleModel {
  id: string;
  context?: number;
  loaded?: boolean;
  filters?: boolean;
  ultracode?: boolean;
  vision?: boolean;
}

/**
 * A fake Kyro console on 127.0.0.1: the device sign-in (discovery, a code,
 * tokens once approve() is called), the account, /v1/models with the
 * console's switches (Filters, Ultracode), chats passed on to a fake model
 * server (each request's body kept), and remote control's socket (hello,
 * ready with the session's address, pings answered).
 */
export class FakeConsole {
  readonly server: Server;
  url = "";
  approved = false;
  /** Each chat request's body as Kyro sent it. */
  readonly chats: any[] = [];
  /** Every request, "METHOD /path". */
  readonly paths: string[] = [];
  /** The hellos remote control sent, and whether a socket is open now. */
  readonly hellos: any[] = [];
  sockets = 0;
  readonly models: ConsoleModel[];
  private upstream: string;
  private open = new Set<Socket>();

  private constructor(upstream: string, models: ConsoleModel[]) {
    this.upstream = upstream.replace(/\/$/, "");
    this.models = models;
    this.server = createServer((req, res) => void this.handle(req, res));
    this.server.on("upgrade", (req, sock) => this.upgrade(req, sock as Socket));
    this.server.on("connection", (s) => {
      this.open.add(s);
      s.on("close", () => this.open.delete(s));
    });
  }

  /** Starts it; chats go on to upstream (a fake model server's /v1 address). */
  static async start(upstream: string, models: ConsoleModel[] = [{ id: "velo", filters: true, ultracode: true }]): Promise<FakeConsole> {
    const c = new FakeConsole(upstream, models);
    await new Promise<void>((r) => c.server.listen(0, "127.0.0.1", () => r()));
    const a = c.server.address();
    c.url = `http://127.0.0.1:${typeof a === "object" && a ? a.port : 0}`;
    return c;
  }

  /** The console's server address, as Kyro saves it. */
  get base(): string {
    return this.url + "/v1";
  }

  approve(): void {
    this.approved = true;
  }

  async stop(): Promise<void> {
    for (const s of this.open) s.destroy();
    await new Promise<void>((r) => this.server.close(() => r()));
  }

  private json(res: ServerResponse, status: number, body: unknown): void {
    res.writeHead(status, { "content-type": "application/json" });
    res.end(JSON.stringify(body));
  }

  private async body(req: IncomingMessage): Promise<string> {
    const parts: Buffer[] = [];
    for await (const b of req) parts.push(b as Buffer);
    return Buffer.concat(parts).toString("utf8");
  }

  private async handle(req: IncomingMessage, res: ServerResponse): Promise<void> {
    const path = (req.url ?? "/").split("?")[0];
    this.paths.push(`${req.method} ${path}`);
    const o = this.url;
    switch (path) {
      case "/.well-known/oauth-authorization-server":
        return this.json(res, 200, {
          issuer: o,
          device_authorization_endpoint: o + "/oauth/device",
          token_endpoint: o + "/oauth/token",
          revocation_endpoint: o + "/oauth/revoke",
          userinfo_endpoint: o + "/oauth/userinfo",
          grant_types_supported: ["urn:ietf:params:oauth:grant-type:device_code", "refresh_token"],
          scopes_supported: ["inference"],
          token_endpoint_auth_methods_supported: ["none"],
        });
      case "/oauth/device":
        await this.body(req);
        return this.json(res, 200, {
          device_code: "dev-" + randomBytes(6).toString("hex"),
          user_code: "KDTS-7Q4X",
          verification_uri: o + "/device",
          verification_uri_complete: o + "/device?code=KDTS-7Q4X",
          expires_in: 600,
          interval: 1,
        });
      case "/oauth/token": {
        const form = new URLSearchParams(await this.body(req));
        if (form.get("grant_type") === "refresh_token" || this.approved) {
          return this.json(res, 200, { access_token: "at-" + randomBytes(8).toString("hex"), refresh_token: "rt-" + randomBytes(8).toString("hex"), token_type: "Bearer", expires_in: 3600 });
        }
        return this.json(res, 400, { error: "authorization_pending" });
      }
      case "/oauth/revoke":
        await this.body(req);
        return this.json(res, 200, {});
      case "/oauth/userinfo":
        return this.json(res, 200, { sub: "u1", name: "Test User", email: "tester@example.invalid", preferred_username: "tester", role: "member" });
      case "/v1/models":
        return this.json(res, 200, {
          object: "list",
          data: this.models.map((m) => ({
            id: m.id,
            object: "model",
            owned_by: "kyro",
            loaded: m.loaded ?? true,
            context_length: m.context ?? 131072,
            max_output_tokens: 16384,
            capabilities: { tools: true, vision: !!m.vision, reasoning: true },
            controls: {
              filters: { type: "toggle", field: "filters", default: true, available: !!m.filters, description: "The model's filter; false is uncensored." },
              ultracode: { type: "toggle", field: "ultracode", default: false, available: !!m.ultracode, needs_thinking: true, description: "Extra passes, slower and smarter." },
            },
          })),
        });
      case "/v1/chat/completions": {
        const raw = await this.body(req);
        try {
          this.chats.push(JSON.parse(raw));
        } catch {
          this.chats.push({ raw });
        }
        const up = await fetch(this.upstream + "/chat/completions", { method: "POST", headers: { "content-type": "application/json" }, body: raw });
        res.writeHead(up.status, { "content-type": up.headers.get("content-type") ?? "application/json" });
        if (!up.body) return void res.end();
        Readable.fromWeb(up.body as any).pipe(res);
        return;
      }
    }
    this.json(res, 404, { error: "not_found" });
  }

  // ---- remote control's socket (RFC 6455, just what the link uses)

  private upgrade(req: IncomingMessage, sock: Socket): void {
    const path = (req.url ?? "/").split("?")[0];
    this.paths.push(`WS ${path}`);
    const key = req.headers["sec-websocket-key"];
    if (path !== "/v1/kyro/remote" || typeof key !== "string") {
      sock.end("HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n");
      return;
    }
    const accept = createHash("sha1").update(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
    sock.write(
      "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
        `Sec-WebSocket-Accept: ${accept}\r\nSec-WebSocket-Protocol: kyro-remote.v1\r\n\r\n`,
    );
    this.sockets++;
    let buf = Buffer.alloc(0);
    let parts: Buffer[] = [];
    let first = true;
    sock.on("close", () => this.sockets--);
    sock.on("error", () => undefined);
    sock.on("data", (d) => {
      buf = Buffer.concat([buf, d]);
      for (;;) {
        if (buf.length < 2) return;
        const fin = (buf[0] & 0x80) !== 0;
        const op = buf[0] & 0x0f;
        const masked = (buf[1] & 0x80) !== 0;
        let len = buf[1] & 0x7f;
        let at = 2;
        if (len === 126) {
          if (buf.length < 4) return;
          len = buf.readUInt16BE(2);
          at = 4;
        } else if (len === 127) {
          if (buf.length < 10) return;
          len = Number(buf.readBigUInt64BE(2));
          at = 10;
        }
        const need = at + (masked ? 4 : 0) + len;
        if (buf.length < need) return;
        const mask = masked ? buf.subarray(at, at + 4) : undefined;
        const payload = Buffer.from(buf.subarray(at + (masked ? 4 : 0), need));
        if (mask) for (let i = 0; i < payload.length; i++) payload[i] ^= mask[i % 4];
        buf = buf.subarray(need);
        if (op === 0x9) {
          sock.write(frame(0xa, payload));
          continue;
        }
        if (op === 0x8) {
          sock.write(frame(0x8, payload.subarray(0, 2)));
          sock.end();
          return;
        }
        if (op === 0x1 || op === 0x2 || op === 0x0) {
          parts.push(payload);
          if (!fin) continue;
          const text = Buffer.concat(parts).toString("utf8");
          parts = [];
          if (first) {
            first = false;
            try {
              this.hellos.push(JSON.parse(text));
            } catch {
              this.hellos.push({ raw: text });
            }
            const ready = {
              type: "ready",
              remote_id: "r-" + randomBytes(4).toString("hex"),
              url: this.url + "/s/" + randomBytes(5).toString("hex"),
              blobs_url: this.url + "/v1/kyro/blobs",
              auth_expires_at: new Date(Date.now() + 3600_000).toISOString(),
              resume_from: 0,
              need_snapshot: true,
              blobs_kept: false,
              viewers: 0,
              device: "Test PC",
              limits: { max_message: 4 << 20, blob_max: 8 << 20, ping_s: 20 },
            };
            sock.write(frame(0x1, Buffer.from(JSON.stringify(ready))));
          }
        }
      }
    });
  }
}

/** One unmasked frame from the server. */
function frame(op: number, payload: Buffer): Buffer {
  const len = payload.length;
  const head = len < 126 ? Buffer.from([0x80 | op, len]) : len < 65536 ? Buffer.from([0x80 | op, 126, len >> 8, len & 0xff]) : Buffer.concat([Buffer.from([0x80 | op, 127]), u64(len)]);
  return Buffer.concat([head, payload]);
}

function u64(n: number): Buffer {
  const b = Buffer.alloc(8);
  b.writeBigUInt64BE(BigInt(n));
  return b;
}

// ---- a fake release feed for Kyro Desktop's updater

/**
 * GitHub's releases list for a newer Kyro Desktop: its installer (a few
 * bytes, never run: the updater only downloads and checks it in a test
 * home) and the checksums file. Returns the feed's address.
 */
export async function releaseFeed(version: string): Promise<{ url: string; requests: string[]; stop: () => Promise<void> }> {
  const requests: string[] = [];
  const setup = Buffer.from("not a real installer: Kyro Desktop's E2E feed\n");
  const name = `KyroDesktop-Setup-${version}.exe`;
  const sums = `${createHash("sha256").update(setup).digest("hex")}  ${name}\n`;
  let origin = "";
  const server = createServer((req, res) => {
    const path = (req.url ?? "/").split("?")[0];
    requests.push(path);
    if (path === "/releases") {
      res.writeHead(200, { "content-type": "application/json" });
      res.end(
        JSON.stringify([
          { tag_name: "v0.1.80", draft: false, prerelease: false, body: "Kyro Code", html_url: origin + "/code", assets: [] },
          {
            tag_name: "desktop-v" + version,
            draft: false,
            prerelease: false,
            body: "Faster sessions.",
            html_url: origin + "/notes",
            assets: [
              { name, browser_download_url: origin + "/dl/" + name, size: setup.length },
              { name: "checksums.txt", browser_download_url: origin + "/dl/checksums.txt", size: sums.length },
            ],
          },
        ]),
      );
    } else if (path === "/dl/" + name) {
      res.writeHead(200, { "content-type": "application/octet-stream", "content-length": String(setup.length) });
      res.end(setup);
    } else if (path === "/dl/checksums.txt") {
      res.writeHead(200, { "content-type": "text/plain" });
      res.end(sums);
    } else {
      res.writeHead(404);
      res.end();
    }
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", () => r()));
  const a = server.address();
  origin = `http://127.0.0.1:${typeof a === "object" && a ? a.port : 0}`;
  return { url: origin + "/releases", requests, stop: () => new Promise<void>((r) => server.close(() => r())) };
}

// ---- the engine's boxes a settings change opens, answered as a user would

/** One answer: for a box whose title matches, pick an option (by its
 * label) or type into its field (and submit). */
export interface Answer {
  title: RegExp;
  pick?: string | RegExp;
  text?: string;
  /** Close it without an answer (Cancel). */
  cancel?: boolean;
}

/** A box seen while driving: its title, its options' labels, what was done. */
export interface Seen {
  title: string;
  options: string[];
  field: boolean;
  did: string;
}

/**
 * Answers the boxes a settings change opens in the Settings dialog, one
 * after another, by the rules; stops once none has shown for quietMs. A
 * box no rule matches fails, with what it showed.
 */
export async function drive(page: Page, rules: Answer[], quietMs = 2500, ms = 60_000): Promise<Seen[]> {
  const seen: Seen[] = [];
  const box = page.locator("[data-testid=settings] dialog.kds-dialog[open], [data-testid=first-run] dialog.kds-dialog[open]").last();
  const end = Date.now() + ms;
  let quietSince = Date.now();
  let lastTitle = "";
  while (Date.now() < end) {
    if (!(await box.isVisible().catch(() => false))) {
      if (Date.now() - quietSince > quietMs) return seen;
      await page.waitForTimeout(100);
      continue;
    }
    const title = ((await box.locator("h2").first().textContent().catch(() => "")) ?? "").trim();
    const options = (await box.locator("button.opt .opt-label").allTextContents().catch(() => [])).map((t) => t.trim());
    const field = (await box.locator("form input").count().catch(() => 0)) > 0;
    const rule = rules.find((r) => r.title.test(title));
    if (!rule) throw new Error(`no answer for the box "${title}" (${options.join(" | ") || (field ? "a field" : "no options")}); seen so far: ${JSON.stringify(seen)}`);
    const key = title + "|" + options.join("|");
    if (key === lastTitle) {
      // the same box still showing: give it a moment (an answer under way)
      await page.waitForTimeout(150);
      continue;
    }
    lastTitle = key;
    let did = "";
    if (rule.cancel) {
      await box.getByRole("button", { name: "Cancel" }).first().click();
      did = "cancel";
    } else if (rule.text !== undefined) {
      const input = box.locator("form input").first();
      await input.fill(rule.text);
      await input.press("Enter");
      did = "text";
    } else if (rule.pick !== undefined) {
      const want = rule.pick;
      const opt = box
        .locator("button.opt")
        .filter({ has: page.locator(".opt-label", { hasText: typeof want === "string" ? new RegExp("^\\s*" + escapeRe(want)) : want }) })
        .first();
      if (!(await opt.count())) throw new Error(`the box "${title}" has no option ${String(want)} (${options.join(" | ")})`);
      await opt.click();
      did = "pick " + String(want);
    }
    seen.push({ title, options, field, did });
    quietSince = Date.now();
    await page.waitForTimeout(200);
  }
  throw new Error(`the boxes went on for ${ms} ms: ${JSON.stringify(seen)}`);
}

/** Waits until a control (a radiogroup, a switch) is no longer busy with its last change. */
export async function settled(l: Locator): Promise<void> {
  await expect(l).not.toHaveAttribute("aria-busy", "true", { timeout: 20_000 });
}

/** The engine's keys.json in a throwaway home (keys go there, not the system's store). */
export const keysFile = (app: App) => join(app.home.dir, "keys.json");

/** A text as a regular expression that matches it literally. */
function escapeRe(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, (c) => "\\" + c);
}
