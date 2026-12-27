// The settings window's link to the engine: Kyro's own settings live in the
// session core (the same code as Kyro Code's /settings), so the window
// reads their rows (desktop.settings) and changes one by opening that row's
// own picker or field (desktop.setting) and answering it. A change is a
// "flow": the engine's prompts one after another (a server's actions, its
// key field, the sign-in code), answered by a script where the window has
// its own control (a switch, a segmented choice) and by the user in the
// settings dialog where the engine asks something only they can answer.
// After a pick the engine goes back to its Settings list: that one is
// closed here, as the window shows the rows itself.
//
// Lists (servers, MCP servers, plugins, rules…) are read the same way: the
// row's picker is opened, its rows kept, and it is closed ("peek").

import { untrack } from "svelte";
import { SvelteSet } from "svelte/reactivity";
import type { CommandAckEvent, DesktopConfig, DesktopExtensions, DesktopResults, Item, PromptOption } from "../../lib/contract";
import type { CommandWithoutId, Session } from "../../lib/session/store.svelte";
import { claimPrompt, settingsPrompts } from "../prompts/held.svelte";

export interface SettingRow {
  key: string;
  label: string;
  value: string;
  desktop?: "hidden" | "own";
  group: string;
}

export interface Said {
  text: string;
  level: "ok" | "info" | "warn" | "error";
}

/** A picker read and closed: its rows as the engine lists them. */
export interface Listed {
  title: string;
  options: PromptOption[];
  note?: string;
  /** Why there is no list (the engine said so instead of opening one). */
  empty?: string;
  error?: string;
}

/** Where a flow starts: a settings row, or a slash command. */
export type Start = { setting: string } | { command: string; args?: string };

/** One answer a flow gives by itself: the option whose label matches (and
 * a picker key, or a field's text to go with it), or a field's text. */
export type Step = { pick: string | RegExp; action?: string; text?: string } | { text: string };

export interface RunOptions {
  /** Read the first picker and close it. */
  peek?: boolean;
  /** No "Saved" beside the control (the caller says what happened). */
  quiet?: boolean;
  /** The engine's own last words beside the control, also when they are a
   * plain yes ("Reloaded: 6 skills…", "Reconnected kd-echo"): an action
   * that saves nothing, where "Saved" would be the wrong word. */
  echo?: boolean;
  /** The lists this change may alter, read again after it. */
  affects?: string[];
}

export interface RunResult {
  ok: boolean;
  /** What the engine said meanwhile (its notices and the command's lines). */
  said: Said[];
  listed?: Listed;
  /** What the engine printed meanwhile (a view such as /hooks). */
  printed: string[];
  message?: string;
}

/** Prompts the settings window opened and answers itself: the rest of the
 * window (the docked cards, the conversation) leaves them alone. The set
 * lives with the prompts area so the conversation reads it without this
 * chunk. */
export { settingsPrompts };

export const NoSession = "Kyro's settings are read from a session. Open a project to change them.";

const quietMs = 1500;
const firstMs = 5000;
const lateMs = 30_000;
const quietLateMs = 4000;

/** The lines a session says of its own, whatever runs: background work
 * that ended, Kyro carrying on with it, the goal, a stop, the queue. They
 * are never what the engine said back to a change made here, so they stay
 * in the conversation even when they come while one runs. */
const sessionNews = new Set(["background", "carry_on", "goal", "queued", "stopped", "taken_back", "secrets", "weekly_limit"]);
export function sessionOwn(it: Item): boolean {
  const f = it.fields as { tag?: string; text?: unknown };
  if (it.kind === "notice") return sessionNews.has(f.tag ?? "");
  return typeof f.text === "string" && /^\s*Kyro carries on\b/.test(f.text);
}

function norm(s: string): string {
  return s.toLowerCase().replace(/\s+/g, " ").trim();
}

/** The option a step names. */
export function findOption(options: PromptOption[], m: string | RegExp): PromptOption | undefined {
  if (typeof m === "string") {
    const want = norm(m);
    return options.find((o) => norm(o.label) === want) ?? options.find((o) => norm(o.label).startsWith(want));
  }
  return options.find((o) => m.test(o.label));
}

/** The engine's own Settings list (its back() after a pick). */
export function isSettingsList(p: Item): boolean {
  return p.kind === "picker" && (p.fields as { title?: string }).title === "Settings";
}

/** The engine's words where they name a terminal way (a slash command, the
 * command line) for what Settings has a control of its own: the window's
 * way instead. product.Say already says Kyro Desktop and the /connect
 * sign-in; here /connect's menu becomes the server's own menu, /mcp and
 * kyro mcp login the row's Sign in, /mode bypass Options. */
export function deskWords(s: string): string {
  return s
    .replace(/\bSign in with \/connect › Sign in with your Kyro account/g, "Sign in under Models and servers (your Kyro console's ⋯ menu › Sign in with your Kyro account)")
    .replace(/:?\s*kyro mcp login \S+,?\s*or \/mcp\b/g, ": Sign in on its row")
    .replace(/,?\s*or \/mcp\b/g, "")
    .replace(/Shift\+Tab or \/mode bypass/g, "Shift Tab or Options");
}

function level(l: unknown): Said["level"] {
  return l === "ok" || l === "warn" || l === "error" ? l : "info";
}

export class EngineLink {
  session = $state<Session | undefined>();
  groups = $state<{ name: string; rows: SettingRow[] }[]>([]);
  readonly rows: Record<string, SettingRow> = $derived(Object.fromEntries(this.groups.flatMap((g) => g.rows.map((r) => [r.key, r]))));
  loaded = $state(false);
  error = $state("");
  /** The engine's prompt the user answers now, in the settings dialog. */
  dialog = $state<Item | undefined>();
  /** The row or command a flow runs for ("" when none). */
  busy = $state("");
  said = $state<Record<string, Said>>({});
  lists = $state<Record<string, Listed | undefined>>({});
  /** Lists a change may have altered: still shown, read again. */
  stale = $state<Record<string, boolean>>({});
  /** Counts changes: a section reads what it shows again when it moves. */
  changes = $state(0);
  /** What the session loaded (desktop.extensions): MCP servers, skills,
   * hooks, guides, plugins, commands, agents, memory, code intelligence. */
  ext = $state<DesktopExtensions | undefined>();
  extError = $state("");
  /** The settings with no /settings row of their own (desktop.config). */
  cfg = $state<DesktopConfig | undefined>();
  cfgError = $state("");
  private extLoading?: Promise<void>;

  private queue: Promise<unknown> = Promise.resolve();
  private waiter?: { resolve: (p: Item | undefined) => void; timer: ReturnType<typeof setTimeout> };
  private dialogDone?: (answered: boolean) => void;
  private seen = new Set<string>();
  private adoptUntil = 0;
  private stopWatch?: () => void;
  private timers = new Map<string, ReturnType<typeof setTimeout>>();
  private peeking = new Set<string>();
  /** Flows running now (a peek too): a box that opens meanwhile is theirs. */
  private running = 0;
  private claims = new Map<string, () => void>();
  /** Boxes this window answered (a peek's close too): theirs to the end,
   * even when the window goes before the engine says they are answered. */
  private answered = new Set<string>();
  /** The user closed the flow's last box without an answer. */
  private closed = false;
  /** What the engine says a moment after a change (a model switched once
   * its server answered) is the change's too: kept out of the conversation
   * until then. */
  private quietUntil = 0;
  private itemsSeen = 0;

  /** Watches the session's open prompt; call once, stop() when done. */
  start(): void {
    this.stopWatch = $effect.root(() => {
      $effect(() => {
        const p = this.session?.prompt;
        untrack(() => this.saw(p));
      });
      $effect(() => {
        const n = this.session?.t.items.length ?? 0;
        untrack(() => this.late(n));
      });
      $effect(() => {
        const d = this.dialog;
        if (d && (d.fields as { resolved?: unknown }).resolved) untrack(() => this.dialogClosed());
      });
    });
  }

  stop(): void {
    // Closing the window answers nothing: a box it left open is closed.
    const d = this.dialog;
    if (d && !(d.fields as { resolved?: unknown }).resolved) void this.answer({ dismiss: true });
    // A box still open after the window goes is the docked cards' again.
    for (const [id, release] of this.claims) {
      const it = this.session?.t.items.find((x) => x.id === id);
      if (it && !(it.fields as { resolved?: unknown }).resolved && it !== d && !this.answered.has(id)) {
        release();
        settingsPrompts.delete(id);
      }
    }
    this.claims.clear();
    this.stopWatch?.();
    this.timers.forEach((t) => clearTimeout(t));
    this.timers.clear();
    if (this.waiter) clearTimeout(this.waiter.timer);
  }

  /** The session the settings are read from (the one on screen). */
  attach(s: Session | undefined): void {
    if (s === this.session) return;
    this.session = s;
    this.itemsSeen = s?.t.items.length ?? 0;
    this.groups = [];
    this.lists = {};
    this.stale = {};
    this.ext = undefined;
    this.cfg = undefined;
    this.cfgError = "";
    this.extError = "";
    this.loaded = false;
    this.error = "";
    if (s) void this.refresh();
  }

  get usable(): boolean {
    return !!this.session && this.session.info.state !== "ended" && !this.session.bye;
  }

  /** Reads the rows again (desktop.settings). */
  async refresh(): Promise<void> {
    const s = this.session;
    if (!s) return;
    try {
      const ack = await s.send({ type: "desktop.settings" });
      if (ack.status === "refused") throw new Error(ack.message || "Kyro could not list its settings.");
      const r = ack.result as DesktopResults["desktop.settings"];
      if (s !== this.session) return;
      this.groups = (r.groups ?? []).map((g) => ({ name: g.name, rows: g.rows.map((row) => ({ ...row, group: g.name })) }));
      this.loaded = true;
      this.error = "";
    } catch (e) {
      this.error = e instanceof Error ? e.message : String(e);
    }
  }

  /** Reads what the session loaded, unless it is known; again with force. */
  loadExt(force = false): Promise<void> {
    const s = this.session;
    if (!s || !this.usable || (this.ext && !force)) return Promise.resolve();
    this.extLoading ??= (async () => {
      try {
        const ack = await s.send({ type: "desktop.extensions" });
        if (s !== this.session) return;
        if (ack.status === "refused") this.extError = ack.message || "Kyro could not list what it loaded.";
        else {
          this.ext = ack.result as DesktopExtensions;
          this.extError = "";
        }
      } catch (e) {
        this.extError = e instanceof Error ? e.message : String(e);
      } finally {
        this.extLoading = undefined;
      }
    })();
    return this.extLoading;
  }

  /** Reads the settings with no /settings row of their own (desktop.config). */
  async loadConfig(force = false): Promise<void> {
    const s = this.session;
    if (!s || !this.usable || (this.cfg && !force)) return;
    try {
      const ack = await s.send({ type: "desktop.config", args: "get" });
      if (s !== this.session) return;
      if (ack.status === "refused") this.cfgError = ack.message || "Kyro could not read these settings.";
      else {
        this.cfg = ack.result as DesktopConfig;
        this.cfgError = "";
      }
    } catch (e) {
      this.cfgError = e instanceof Error ? e.message : String(e);
    }
  }

  /** Sets one of them; "Saved" beside its row (key), or why not. With
   * reload, a change only a reload loads (hooks, rules, skill folders) is
   * loaded into this session at once, unless Kyro is working. */
  async setConfig(key: string, name: string, value: unknown, opts: { reload?: boolean; affects?: string[] } = {}): Promise<boolean> {
    const s = this.session;
    if (!s || !this.usable) return false;
    this.busy = key;
    try {
      const ack = await s.send({ type: "desktop.config", args: "set", name, value });
      if (ack.status === "refused") throw new Error(ack.message || "Kyro did not save that.");
      this.cfg = ack.result as DesktopConfig;
      this.busy = "";
      if (opts.reload) {
        if (s.status?.state === "working") {
          this.say(key, "Saved. It loads when Kyro finishes this turn and you reload extensions.", "info");
          return true;
        }
        await this.command(key, "reload", "", [], { quiet: true, affects: opts.affects ?? ["ext"] });
      }
      this.say(key, "Saved", "ok");
      return true;
    } catch (e) {
      this.say(key, e instanceof Error ? e.message : String(e), "error");
      return false;
    } finally {
      if (this.busy === key) this.busy = "";
    }
  }

  /** How a permission pattern reads ("running git push"), "" when it reads as nothing. */
  async describe(pattern: string): Promise<string> {
    const s = this.session;
    if (!s || !this.usable || !pattern.trim()) return "";
    try {
      const ack = await s.send({ type: "desktop.config", args: "describe", value: pattern });
      return ack.status === "refused" ? "" : ((ack.result as { reads?: string } | undefined)?.reads ?? "");
    } catch {
      return "";
    }
  }

  /** Adds, changes or deletes a memory note (desktop.memory), as /memory does. */
  async memory(args: "add" | "change" | "delete", name?: string, text?: string): Promise<boolean> {
    const s = this.session;
    if (!s || !this.usable) return false;
    try {
      const ack = await s.send({ type: "desktop.memory", args, name, value: text === undefined ? undefined : { text } });
      if (ack.status === "refused") throw new Error(ack.message || "Kyro did not change its memory.");
      const r = ack.result as DesktopResults["desktop.memory"] | undefined;
      if (r && this.ext) this.ext.memory = r.memory;
      this.say("memory", { add: "Saved", change: "Changed", delete: "Deleted" }[args], "ok");
      return true;
    } catch (e) {
      this.say("memory", e instanceof Error ? e.message : String(e), "error");
      return false;
    }
  }

  value(key: string): string {
    return this.rows[key]?.value ?? "";
  }

  has(key: string): boolean {
    return key in this.rows;
  }

  /** Changes a setting: opens its row and answers with steps; whatever
   * the engine asks beyond them goes to the user. */
  change(key: string, steps: Step[] = [], opts: RunOptions = {}): Promise<RunResult> {
    return this.run(key, { setting: key }, steps, opts);
  }

  /** Runs a slash command the same way (its pickers and fields). */
  command(key: string, name: string, args = "", steps: Step[] = [], opts: RunOptions = {}): Promise<RunResult> {
    return this.run(key, { command: name, args }, steps, opts);
  }

  /** A list to read: not known yet, or a change may have altered it. */
  wants(key: string): boolean {
    return !this.lists[key] || !!this.stale[key];
  }

  /** Reads a row's list (its picker) unless it is known; again with force.
   * A stale list stays on screen until the new one comes (no flash of an
   * empty card after each change). */
  list(key: string, start: Start = { setting: key }, force = false): void {
    if (!this.usable || this.peeking.has(key) || (!force && !this.wants(key))) return;
    this.peeking.add(key);
    void this.run(key, start, [], { peek: true }).then((r) => {
      this.peeking.delete(key);
      this.lists[key] = r.listed ?? { title: "", options: [], empty: r.said.at(-1)?.text ?? r.printed.at(-1), error: r.ok ? undefined : r.message };
      delete this.stale[key];
    });
  }

  /** Answers the prompt in the dialog. */
  async answer(a: { option_id?: string; action?: string; text?: string; dismiss?: boolean }): Promise<void> {
    const p = this.dialog;
    if (!p) return;
    const done = this.dialogDone;
    this.dialog = undefined;
    this.dialogDone = undefined;
    try {
      await this.reply(p, a);
    } catch (e) {
      this.say(this.busy || "dialog", e instanceof Error ? e.message : String(e), "error");
    }
    done?.(!a.dismiss);
  }

  say(key: string, text: string, lvl: Said["level"] = "ok"): void {
    this.said[key] = { text: deskWords(text), level: lvl };
    clearTimeout(this.timers.get(key));
    this.timers.set(
      key,
      setTimeout(() => {
        delete this.said[key];
        this.timers.delete(key);
      }, lvl === "ok" ? 2200 : 8000),
    );
  }

  /** What was said beside a control goes (the change it was about worked since). */
  unsay(key: string): void {
    clearTimeout(this.timers.get(key));
    this.timers.delete(key);
    delete this.said[key];
  }

  // ---- flows

  private run(key: string, start: Start, steps: Step[], opts: RunOptions): Promise<RunResult> {
    const job = this.queue.then(() => this.runNow(key, start, [...steps], opts));
    this.queue = job.catch(() => undefined);
    return job;
  }

  private async runNow(key: string, start: Start, steps: Step[], opts: RunOptions): Promise<RunResult> {
    const s = this.session;
    if (!s || !this.usable) return { ok: false, said: [], printed: [], message: NoSession };
    if (!opts.peek) this.busy = key;
    this.running += 1;
    this.closed = false;
    const from = s.t.items.length;
    let listed: Listed | undefined;
    let lines: Said[] = [];
    try {
      const cmd: CommandWithoutId =
        "setting" in start ? { type: "desktop.setting", name: start.setting } : { type: "run_command", name: start.command, args: start.args };
      const ack = await s.send(cmd);
      lines = (ack.lines ?? []).map((l) => ({ text: l.text, level: level(l.level) }));
      if (ack.status === "refused") throw new Error(ack.message || "Kyro refused that.");
      if (ack.status === "prompt") {
        const first = await this.next(firstMs);
        listed = await this.follow(first, steps, !!opts.peek);
      }
      const said = this.saidSince(s, from, lines);
      if (!opts.peek && !opts.quiet) {
        // "Saved" for a change the engine confirmed (or left unsaid); its
        // own words for anything else ("Sign-in stopped. Nothing was
        // saved.", a refusal); nothing when the user closed its box.
        const last = said.at(-1);
        const cut = (t: string) => (t.length > 140 ? t.slice(0, 139) + "…" : t);
        if (last && (last.level !== "ok" || opts.echo)) this.say(key, cut(last.text), last.level === "info" && opts.echo ? "ok" : last.level);
        // with echo and nothing said, the control shows what happened (a switch on, a server reconnected)
        else if (!opts.echo && (last || !this.closed)) this.say(key, "Saved", "ok");
        // and a warning left from before (remote control needing the sign-in, now done) goes
        else if (opts.echo && !last) this.unsay(key);
      }
      return { ok: true, said, listed, printed: this.printedSince(s, from) };
    } catch (e) {
      const message = e instanceof Error ? e.message : String(e);
      if (!opts.peek) this.say(key, message, "error");
      return { ok: false, said: this.saidSince(s, from, lines), listed, printed: this.printedSince(s, from), message };
    } finally {
      this.running -= 1;
      if (!opts.peek) {
        this.busy = "";
        this.adoptUntil = Date.now() + lateMs;
        this.quietUntil = Date.now() + quietLateMs;
        for (const k of opts.affects ?? [key]) {
          if (this.lists[k]) this.stale[k] = true;
          if (k === "ext") void this.loadExt(true);
        }
        this.changes += 1;
        await this.refresh();
      }
    }
  }

  /** Follows the prompts a flow opens until none comes. Returns the first
   * picker's rows for a peek. */
  private async follow(first: Item | undefined, steps: Step[], peek: boolean): Promise<Listed | undefined> {
    let p = first;
    let listed: Listed | undefined;
    this.closed = false;
    while (p) {
      if (isSettingsList(p)) {
        await this.reply(p, { dismiss: true });
        break;
      }
      if (peek) {
        const f = $state.snapshot(p.fields) as { title?: string; options?: PromptOption[]; note?: string; label?: string };
        listed = { title: f.title ?? f.label ?? "", options: f.options ?? [], note: f.note };
        await this.reply(p, { dismiss: true });
        if (p.kind === "field") {
          // A dismissed field says "Cancelled." and may go back: close that too.
          const back = await this.next(400);
          if (back && isSettingsList(back)) await this.reply(back, { dismiss: true });
        }
        break;
      }
      const step = steps.shift();
      let auto = false;
      if (step && p.kind === "picker" && "pick" in step) {
        const o = findOption((p.fields as { options?: PromptOption[] }).options ?? [], step.pick);
        if (o && !o.disabled) {
          await this.reply(p, { option_id: o.id, action: step.action, text: step.text });
          auto = true;
        }
      } else if (step && p.kind === "field" && !("pick" in step)) {
        await this.reply(p, { text: step.text });
        auto = true;
      }
      if (!auto) {
        steps.length = 0; // the user takes over from here
        if (!(await this.ask(p))) this.closed = true;
      }
      p = await this.next(quietMs);
    }
    return listed;
  }

  private async reply(p: Item, a: { option_id?: string; action?: string; text?: string; dismiss?: boolean }): Promise<CommandAckEvent> {
    const s = this.session;
    if (!s) throw new Error(NoSession);
    this.answered.add(p.id);
    const ack = await s.send({ type: "answer", request_id: p.id, ...a });
    // Answered: if the engine opens the same box again it is new to us.
    this.seen.delete(p.id);
    if (ack.status === "refused") throw new Error(ack.message || "Kyro refused that answer.");
    return ack;
  }

  private ask(p: Item): Promise<boolean> {
    return new Promise((resolve) => {
      this.dialog = p;
      this.dialogDone = resolve;
    });
  }

  private dialogClosed(): void {
    const done = this.dialogDone;
    this.dialog = undefined;
    this.dialogDone = undefined;
    done?.(true);
  }

  /** The next prompt the session opens (one it has open now, not yet taken, counts). */
  private next(ms: number): Promise<Item | undefined> {
    const cur = this.session?.prompt;
    if (cur && !this.seen.has(cur.id)) {
      this.take(cur);
      return Promise.resolve(cur);
    }
    return new Promise((resolve) => {
      const timer = setTimeout(() => {
        this.waiter = undefined;
        resolve(undefined);
      }, ms);
      this.waiter = { resolve, timer };
    });
  }

  private take(p: Item): void {
    this.seen.add(p.id);
    settingsPrompts.add(p.id);
    // The docked cards leave it to the settings dialog (while it is open).
    if (!this.claims.has(p.id)) this.claims.set(p.id, claimPrompt(p.id));
  }

  private saw(p: Item | undefined): void {
    if (!p || this.seen.has(p.id)) return;
    const w = this.waiter;
    if (w) {
      this.waiter = undefined;
      clearTimeout(w.timer);
      this.take(p);
      w.resolve(p);
      return;
    }
    // A box that comes a while after a change (a sign-in code the console
    // took a moment to give) belongs to it, while nothing else runs.
    if (this.running === 0 && !this.busy && Date.now() < this.adoptUntil && (p.kind === "picker" || p.kind === "field")) {
      this.take(p);
      const job = this.queue.then(async () => {
        this.busy = "late";
        try {
          await this.follow(p, [], false);
        } finally {
          this.busy = "";
          this.changes += 1;
          void this.refresh();
        }
      });
      this.queue = job.catch(() => undefined);
    }
  }

  /** Notices and output that come while a change runs, or just after it,
   * are said beside its control: the conversation leaves them out. */
  private late(n: number): void {
    const items = this.session?.t.items ?? [];
    const from = Math.min(this.itemsSeen, n);
    this.itemsSeen = n;
    if (this.running === 0 && !this.busy && Date.now() > this.quietUntil) return;
    for (const it of items.slice(from, n)) {
      if (!it.parent && (it.kind === "notice" || it.kind === "command_output") && !sessionOwn(it)) settingsPrompts.add(it.id);
    }
  }

  private printedSince(s: Session, from: number): string[] {
    const out: string[] = [];
    for (const it of s.t.items.slice(from)) {
      if (it.kind !== "command_output" || sessionOwn(it)) continue;
      settingsPrompts.add(it.id); // shown here, not in the conversation
      const t = (it.fields as { text?: unknown }).text;
      if (typeof t === "string") out.push(t);
      else if (t && typeof t === "object" && "preview" in t) out.push(String((t as { preview?: string }).preview ?? ""));
    }
    return out;
  }

  private saidSince(s: Session, from: number, lines: Said[]): Said[] {
    const out = [...lines];
    for (const it of s.t.items.slice(from)) {
      if (it.kind === "notice" && !sessionOwn(it)) {
        settingsPrompts.add(it.id); // said beside the control, not in the conversation
        const f = it.fields as { text?: string; level?: string };
        if (f.text) out.push({ text: f.text, level: level(f.level) });
      }
    }
    return out;
  }
}
