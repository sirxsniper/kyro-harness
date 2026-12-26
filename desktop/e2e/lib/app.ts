// The real Kyro Desktop window, started with a throwaway home and driven
// over WebView2's debugging port (CDP) with Playwright: start it, talk to
// its sessions, read and click what is on screen, record the backend's
// events, call the backend's methods, take screenshots, measure its
// processes, and quit it the way the user's own `kyro-desktop --quit` does.

import { spawn, spawnSync, type ChildProcess } from "node:child_process";
import { existsSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { chromium, type Browser, type Page, type Locator } from "playwright-core";
import { appExe, freePort, removeDir, scratch, sleep, until } from "./env.ts";
import { FakeModel, type Script } from "./fake.ts";
import { appEnv, makeHome, type Home, type HomeOptions } from "./home.ts";
import { sample, usage, describe, type TreeUsage } from "./procs.ts";

/** The Go service the frontend calls (CONTRACT.md, section 0). */
export const goService = "github.com/sirxsniper/kyro-harness/desktop/internal/ui.Desktop.";

export interface LaunchOptions extends HomeOptions {
  /** The fake model server's script (a fake server is started unless `fake` or `noServer`). */
  script?: Script | string;
  /** A fake server already running, to share. */
  fake?: FakeModel;
  /** No model server at all. */
  noServer?: boolean;
  /** Open the project when the app starts (true, the default), another folder, or none (false). */
  folder?: boolean | string;
  /** More environment for the app. */
  env?: Record<string, string>;
  /** A word for the run folder's name. */
  name?: string;
  /** Wait for the first session to be ready (default: when a folder is opened). */
  waitReady?: boolean;
  /** Where screenshots go (default: the throwaway folder's shots, removed with it). */
  shots?: string;
  /** A home made before (kept by an earlier quit({keep: true})): started again in it, as a warm start. */
  home?: Home;
  /** The window's program (default appExe(): $KD_APP_EXE or desktop/bin): an installed or portable one. */
  exe?: string;
}

/** A transcript item (CONTRACT.md 5.3). */
export interface Item {
  id: string;
  kind: string;
  parent?: string;
  fields: Record<string, any>;
}

/** A backend event the page received, as recorded. */
export interface Recorded {
  name: string;
  at: number;
  data: any;
}

export class App {
  readonly home: Home;
  readonly fake?: FakeModel;
  readonly cdpPort: number;
  /** The window's program file. */
  exe = "";
  /** When the window's process was started (ms). */
  launchedAt = 0;
  readonly shots: string;
  proc!: ChildProcess;
  browser!: Browser;
  page!: Page;
  private ownFake: boolean;
  private stderr = "";

  private constructor(home: Home, fake: FakeModel | undefined, ownFake: boolean, cdpPort: number, shots?: string) {
    this.home = home;
    this.fake = fake;
    this.ownFake = ownFake;
    this.cdpPort = cdpPort;
    this.shots = shots ?? join(home.root, "shots");
  }

  /** The window's process id. */
  get pid(): number {
    return this.proc.pid ?? 0;
  }

  /** WebView2's data folder for this home (the app puts it under the home when isolated). */
  get webviewDir(): string {
    return join(this.home.dir, "desktop", "webview");
  }

  /** Starts the app with a throwaway home (and a fake model server) and connects to its window. */
  static async launch(o: LaunchOptions = {}): Promise<App> {
    const exe = o.exe ?? appExe();
    if (!existsSync(exe)) throw new Error(`${exe} is missing: build it with desktop/scripts/build.ps1 (or run scripts/e2e.ps1)`);
    let fake = o.fake;
    const ownFake = !fake && !o.noServer;
    if (ownFake) fake = await FakeModel.start(o.script ?? { models: [{ id: "fake-model", context: 131072, reasoning: true }] });
    else if (fake && o.script) await fake.setScript(o.script);
    let model = o.model;
    if (fake && model === undefined) {
      const s = typeof o.script === "object" ? o.script : undefined;
      model = s?.models?.[0]?.id ?? "fake-model";
    }
    const home = o.home ?? makeHome(scratch((o.name ?? "app").replace(/[^a-z0-9]/gi, "").slice(0, 12) + "-"), { ...o, server: o.noServer ? undefined : fake?.url, model });
    const port = await freePort();
    const app = new App(home, fake, ownFake, port, o.shots);
    app.exe = exe;
    mkdirSync(app.shots, { recursive: true });
    const args: string[] = [];
    const folder = o.folder ?? true;
    if (folder) args.push(typeof folder === "string" ? folder : home.project);
    app.launchedAt = Date.now();
    app.proc = spawn(exe, args, {
      cwd: home.root,
      env: appEnv(home, { KYRO_DESKTOP_CDP_PORT: String(port), ...(o.env ?? {}) }),
      stdio: ["ignore", "ignore", "pipe"],
      windowsHide: false,
    });
    app.proc.stderr?.on("data", (b) => (app.stderr = (app.stderr + String(b)).slice(-8000)));
    try {
      await app.connect();
      await app.installRecorder();
      if (o.waitReady ?? !!folder) await app.waitReady();
    } catch (e) {
      await app.quit({ keep: true }).catch(() => {});
      throw new Error(`${String(e)}\n${app.stderr}`);
    }
    return app;
  }

  /** Connects over CDP once WebView2 listens, and takes the app's page. */
  private async connect(): Promise<void> {
    const url = `http://127.0.0.1:${this.cdpPort}`;
    this.browser = await until(
      "WebView2's debugging port",
      async () => {
        if (this.proc.exitCode !== null) throw new Error(`kyro-desktop ended (${this.proc.exitCode})`);
        return await chromium.connectOverCDP(url, { timeout: 2000 });
      },
      30_000,
      150,
    );
    this.page = await until(
      "the app's page",
      () => {
        for (const c of this.browser.contexts()) {
          for (const p of c.pages()) {
            if (!p.url().startsWith("about:") && !p.url().startsWith("devtools:")) return p;
          }
        }
        return undefined;
      },
      15_000,
    );
    await this.page.waitForLoadState("domcontentloaded");
  }

  /** Records every backend event the page gets (window.__kd.events); kept on a reload. */
  private async installRecorder(): Promise<void> {
    const recorder = () => {
      const w = window as any;
      if (w.__kd) return;
      const kd = (w.__kd = { events: [] as any[], frames: 0, max: 20000 });
      const wrap = (f: any) =>
        function (this: any, ev: any) {
          try {
            if (ev && typeof ev.name === "string") {
              if (ev.name === "kd:frame") kd.frames++;
              kd.events.push({ name: ev.name, at: Date.now(), data: ev.data });
              if (kd.events.length > kd.max) kd.events.splice(0, kd.events.length - kd.max);
            }
          } catch {
            /* never in the app's way */
          }
          return f.call(this, ev);
        };
      w._wails = w._wails || {};
      let inner = w._wails.dispatchWailsEvent;
      Object.defineProperty(w._wails, "dispatchWailsEvent", {
        configurable: true,
        get: () => (inner ? wrap(inner) : undefined),
        set: (f) => (inner = f),
      });
    };
    await this.page.context().addInitScript(recorder);
    await this.page.evaluate(recorder);
  }

  /** Calls a backend method by its Go name ("Boot", "OpenSession", "Command" …), as the frontend does. */
  async call<T = any>(method: string, ...args: unknown[]): Promise<T> {
    return await this.page.evaluate(
      async ({ name, args }) => {
        const r = await fetch(location.origin + "/wails/runtime", {
          method: "POST",
          headers: { "x-wails-client-id": "kd-e2e", "Content-Type": "application/json" },
          body: JSON.stringify({ object: 0, method: 0, args: { "call-id": "kd-e2e-" + Math.random().toString(36).slice(2), methodName: name, args } }),
        });
        const text = await r.text();
        if (!r.ok) throw new Error(`${name}: ${r.status} ${text}`);
        return text ? JSON.parse(text) : undefined;
      },
      { name: goService + method, args },
    );
  }

  /** The sessions running now. */
  async sessions(): Promise<{ id: string; folder: string; state: string; pid: number; conversation: string }[]> {
    return (await this.call("Sessions")) ?? [];
  }

  /** Waits until a session is ready (its core said hello). */
  async waitReady(ms = 30_000): Promise<string> {
    const s = await until("a session to be ready", async () => (await this.sessions()).find((s) => s.state === "ready"), ms, 150);
    return s.id;
  }

  /** The events recorded so far (of one name, if given). */
  async events(name?: string): Promise<Recorded[]> {
    return await this.page.evaluate((n) => ((window as any).__kd?.events ?? []).filter((e: any) => !n || e.name === n), name);
  }

  /** Forgets the events recorded so far. */
  async clearEvents(): Promise<void> {
    await this.page.evaluate(() => {
      const kd = (window as any).__kd;
      if (kd) kd.events.length = 0;
    });
  }

  /** Waits for a backend event (of a name, for which pred holds). */
  async waitForEvent(name: string, pred: (data: any) => boolean = () => true, ms = 30_000): Promise<Recorded> {
    return await until(`the event ${name}`, async () => (await this.events(name)).find((e) => pred(e.data)), ms, 100);
  }

  /** The session protocol's events in the frames recorded (each with its session). */
  async protocolEvents(): Promise<{ session: string; type: string; [k: string]: any }[]> {
    const out: any[] = [];
    for (const e of await this.events("kd:frame")) {
      const f = typeof e.data?.frame === "string" ? JSON.parse(e.data.frame) : e.data?.frame;
      if (f?.t === "events") for (const ev of f.events ?? []) out.push({ session: e.data.session, ...ev });
    }
    return out;
  }

  private nextCommand = 0;

  /**
   * Sends one command of the session protocol to a session through the
   * backend (as the frontend's Session.send does) and returns its result
   * (the command_ack event).
   */
  async command(session: string, cmd: Record<string, unknown>, files: Record<string, string> = {}, ms = 30_000): Promise<any> {
    const id = `e2e${++this.nextCommand}x${Date.now().toString(36)}`;
    await this.call("Command", session, { ...cmd, id }, files);
    return await until(`the result of ${String(cmd.type)}`, async () => (await this.protocolEvents()).find((e) => e.type === "command_ack" && e.command_id === id), ms, 50);
  }

  /**
   * A session's transcript and state as the frontend's store keeps them,
   * from the frames recorded (a session started before the recorder was
   * installed misses its first snapshot: open sessions after launch with
   * `folder: false` when a test needs all of it).
   */
  async transcript(session: string): Promise<{ items: Item[]; state: Record<string, any> }> {
    const items: Item[] = [];
    const state: Record<string, any> = {};
    const at = (id: string) => items.findIndex((x) => x.id === id);
    const drop = (gone: Set<string>) => {
      for (let i = 0; i < items.length; ) {
        const x = items[i];
        if (gone.has(x.id) || (x.parent && gone.has(x.parent))) {
          gone.add(x.id);
          items.splice(i, 1);
        } else i++;
      }
    };
    for (const ev of await this.protocolEvents()) {
      if (ev.session !== session) continue;
      switch (ev.type) {
        case "snapshot":
          items.length = 0;
          for (const it of ev.items ?? []) items.push({ ...it, fields: { ...(it.fields ?? {}) } });
          for (const k of Object.keys(state)) delete state[k];
          Object.assign(state, ev.state ?? {});
          break;
        case "item_add": {
          const it = { id: ev.id, kind: ev.kind, parent: ev.parent, fields: { ...(ev.fields ?? {}) } };
          const i = at(ev.id);
          if (i >= 0) items[i] = it;
          else items.push(it);
          break;
        }
        case "item_update": {
          const i = at(ev.id);
          if (i >= 0) for (const [k, v] of Object.entries(ev.fields ?? {})) v === null ? delete items[i].fields[k] : (items[i].fields[k] = v);
          break;
        }
        case "item_append": {
          const i = at(ev.id);
          if (i >= 0) items[i].fields[ev.field] = (typeof items[i].fields[ev.field] === "string" ? items[i].fields[ev.field] : "") + ev.text;
          break;
        }
        case "item_remove":
          drop(new Set([ev.id]));
          break;
        case "item_truncate": {
          const i = items.findIndex((x) => x.id === ev.id && !x.parent);
          if (i >= 0) drop(new Set(items.slice(i).filter((x) => !x.parent).map((x) => x.id)));
          break;
        }
        case "state": {
          const { type: _t, session: _s, ...parts } = ev;
          Object.assign(state, parts);
          break;
        }
      }
    }
    return { items, state };
  }

  /** Waits for an item of a session that matches, and returns it. */
  async waitForItem(session: string, pred: (it: Item) => boolean, what = "an item", ms = 30_000): Promise<Item> {
    return await until(what, async () => (await this.transcript(session)).items.findLast(pred), ms, 100);
  }

  /** The text on screen. */
  async screenText(): Promise<string> {
    return await this.page.evaluate(() => document.body.innerText);
  }

  /** Waits until the screen shows a text. */
  async waitForText(text: string | RegExp, ms = 30_000): Promise<void> {
    await until(
      `"${text}" on screen`,
      async () => {
        const t = await this.screenText();
        return typeof text === "string" ? t.includes(text) : text.test(t);
      },
      ms,
      100,
    );
  }

  /** An element by its role and accessible name. */
  byRole(role: Parameters<Page["getByRole"]>[0], name: string | RegExp): Locator {
    return this.page.getByRole(role, { name });
  }

  /** Clicks an element by its role and accessible name ("button", "Close"). */
  async click(role: Parameters<Page["getByRole"]>[0], name: string | RegExp): Promise<void> {
    await this.byRole(role, name).first().click();
  }

  /** Clicks an element by its label, its text or its title. */
  async clickLabel(label: string | RegExp): Promise<void> {
    const byLabel = this.page.getByLabel(label);
    if ((await byLabel.count()) > 0) return await byLabel.first().click();
    const byText = this.page.getByText(label);
    if ((await byText.count()) > 0) return await byText.first().click();
    await this.page.getByTitle(label).first().click();
  }

  /** The message box. */
  composer(): Locator {
    return this.page
      .getByRole("textbox", { name: /message/i })
      .or(this.page.locator("[data-testid=composer] textarea, [data-testid=composer] [contenteditable=true]"))
      .first();
  }

  /** Types a message into the message box and sends it with Enter. */
  async sendMessage(text: string): Promise<void> {
    const box = this.composer();
    await box.waitFor({ state: "visible", timeout: 15_000 });
    await box.fill(text);
    await box.press("Enter");
  }

  /** Brings the window back to the front (from minimised too), as starting the app again does: the second launch hands over to this one and exits. */
  async front(): Promise<void> {
    spawnSync(this.exe, [], { env: appEnv(this.home), timeout: 15_000, windowsHide: true });
    await sleep(500);
  }

  /** A screenshot into the run's folder; returns its path. */
  async screenshot(name: string): Promise<string> {
    const p = join(this.shots, name.replace(/[^a-z0-9.-]/gi, "-") + ".png");
    await this.page.screenshot({ path: p });
    return p;
  }

  /** Samples the app's processes for seconds and says what they used. */
  async measure(seconds = 10, everyMs = 1000): Promise<TreeUsage & { text: string }> {
    const u = usage(await sample(seconds, everyMs), this.pid, this.webviewDir);
    return { ...u, text: describe(u) };
  }

  /** Quits the app as `kyro-desktop --quit` does (same home), stops the fake server it started, and removes the throwaway folder unless keep. */
  async quit(o: { keep?: boolean } = {}): Promise<void> {
    try {
      await this.browser?.close();
    } catch {
      /* the connection may be gone already */
    }
    if (this.proc && this.proc.exitCode === null) {
      const exited = new Promise<void>((r) => this.proc.once("exit", () => r()));
      spawnSync(this.exe, ["--quit"], { env: appEnv(this.home), timeout: 15_000, windowsHide: true });
      const ok = await Promise.race([exited.then(() => true), sleep(15_000).then(() => false)]);
      if (!ok && this.proc.exitCode === null) {
        // Not ended: end the window and what it started (its process tree, ours alone).
        spawnSync("taskkill", ["/PID", String(this.pid), "/T", "/F"], { windowsHide: true });
        await Promise.race([exited, sleep(5000)]);
      }
    }
    if (this.ownFake) await this.fake?.stop();
    // The cores end with the window; give them a moment to let go of their files.
    await sleep(300);
    if (!o.keep) await removeDir(this.home.root);
  }
}
