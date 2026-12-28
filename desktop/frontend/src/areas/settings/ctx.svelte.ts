// What every settings section reads: the backend, the engine's settings
// (EngineLink), the window's own prefs, the app and its updates, and the
// setup questions (SetupAsks). One object, handed down through Svelte's
// context.

import { getContext, setContext } from "svelte";
import type { AppInfo, Backend, Prefs, PrefsPatch, SetupAsk, SetupLine, SetupResult, UpdateInfo } from "../../lib/contract";
import { defaultPrefs } from "../../lib/contract";
import type { EngineLink, Said } from "./engine.svelte";
import { askThrough, type AskOptions, type SkillAnswers, type SkillChoice } from "./sections/skills";

/** Where the prefs live: the shell's App (getApp()) when the window has
 * one, so a change shows everywhere at once; else this store's own. */
export interface PrefsHome {
  prefs: Prefs;
  applyLook?: () => void;
}

/** The window's own settings (prefs.json): changed at once, saved by the backend. */
export class PrefsStore {
  private own = $state<Prefs>(defaultPrefs());
  said = $state<Record<string, Said>>({});
  private backend: Backend;
  private home?: PrefsHome;
  private timers = new Map<string, ReturnType<typeof setTimeout>>();

  constructor(backend: Backend, initial?: Prefs, home?: PrefsHome) {
    this.backend = backend;
    this.home = home;
    if (initial) this.own = initial;
  }

  get p(): Prefs {
    return this.home ? this.home.prefs : this.own;
  }

  private put(p: Prefs): void {
    if (this.home) {
      this.home.prefs = p;
      this.home.applyLook?.();
    } else {
      this.own = p;
      applyLook(p);
    }
  }

  /** Follows changes from other windows (without the shell); returns the stop. */
  listen(): () => void {
    if (this.home) return () => undefined;
    return this.backend.on("kd:prefs", (p) => this.put(p));
  }

  async set(patch: PrefsPatch, key: string = Object.keys(patch)[0]): Promise<void> {
    const before = $state.snapshot(this.p) as Prefs;
    const next = { ...before, ...patch, keys: patch.keys ? { ...before.keys, ...patch.keys } : before.keys } as Prefs;
    this.put(next);
    try {
      this.put(await this.backend.setPrefs(patch));
      this.say(key, "Saved", "ok");
    } catch (e) {
      this.put(before);
      this.say(key, e instanceof Error ? e.message : String(e), "error");
    }
  }

  say(key: string, text: string, level: Said["level"]): void {
    this.said[key] = { text, level };
    clearTimeout(this.timers.get(key));
    this.timers.set(
      key,
      setTimeout(() => delete this.said[key], level === "ok" ? 2000 : 8000),
    );
  }
}

/** The window's look from its prefs, on the root element, as the shell
 * does it (used only where no shell runs: the settings' own dev page). */
export function applyLook(p: Prefs): void {
  const root = document.documentElement;
  if (p.theme === "system") delete root.dataset.theme;
  else root.dataset.theme = p.theme;
  const dark = p.theme === "dark" || (p.theme === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
  root.dataset.resolved = dark ? "dark" : "light";
  root.dataset.palette = p.palette;
  root.dataset.motion = p.motion === "full" && matchMedia("(prefers-reduced-motion: reduce)").matches ? "reduced" : p.motion;
  root.dataset.density = p.density;
  root.style.setProperty("--kd-font-size", p.fontSize + "px");
}

/** A question the engine's setup asks before it acts (installing a plugin,
 * adding an MCP server, a skill): its lines, the question, the options; the
 * last option is always "no". A pick list (ask.multi) is answered with the
 * rows ticked (pick). */
export interface SetupQuestion {
  ask: SetupAsk;
  lines: SetupLine[];
  /** Where it is among several ("2 of 3"). */
  note?: string;
  answer: (i: number) => void;
  pick?: (rows: number[]) => void;
}

export class SetupAsks {
  current = $state<SetupQuestion | undefined>();

  /** Runs a setup call; asks its question when it has one, then calls it
   * again with yes (and the option chosen). Undefined when the user said no. */
  async run(call: (yes: boolean, answer?: number) => Promise<SetupResult>): Promise<SetupResult | undefined> {
    const first = await call(false);
    if (first.done || !first.ask) return first;
    const i = await new Promise<number>((resolve) => {
      this.current = {
        ask: first.ask!,
        lines: first.lines,
        answer: (n) => {
          this.current = undefined;
          resolve(n);
        },
      };
    });
    if (i < 0 || i >= first.ask.options.length - 1) return undefined;
    return call(true, i);
  }

  /** Runs a kyro skill call through its questions, each answered with its
   * id (askThrough, CONTRACT.md 4b). Undefined when the user said no. */
  skill(call: (a: SkillAnswers) => Promise<SetupResult>, o: AskOptions & { note?: string } = {}): Promise<SetupResult | undefined> {
    return askThrough(
      call,
      (r) =>
        new Promise<SkillChoice>((resolve) => {
          this.current = {
            ask: r.ask!,
            lines: r.lines,
            note: o.note,
            answer: (i) => {
              this.current = undefined;
              resolve(i < 0 ? undefined : { option: i });
            },
            pick: (rows) => {
              this.current = undefined;
              resolve({ picks: rows });
            },
          };
        }),
      o,
    );
  }
}

export interface SettingsCtx {
  backend: Backend;
  engine: EngineLink;
  prefs: PrefsStore;
  setup: SetupAsks;
  readonly app: AppInfo;
  update: { info: UpdateInfo | undefined };
  /** The project the session is in ("" without one). */
  readonly folder: string;
  /** Opens one of the window's own dialogs. */
  open(dialog: "import" | "remote"): void;
  /** Shows another section (a link row: "Skills have their own section"). */
  go(section: string): void;
}

/** The context's key (a server-side render test sets it with render's context). */
export const settingsKey = Symbol("kd-settings");
const key = settingsKey;

export function setSettings(c: SettingsCtx): void {
  setContext(key, c);
}

export function settings(): SettingsCtx {
  return getContext<SettingsCtx>(key);
}
