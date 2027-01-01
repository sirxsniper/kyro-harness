// The window's own state, one object every area can read (getApp()): the
// backend, the sessions, the prefs, the projects, the window, which view
// and popover are open, the toasts and dialogs waiting. The shell makes it
// once (App.svelte) and keeps it up to date from the backend's events; it
// also applies the look (theme, palette, motion, text size, density) to
// <html>, and tells the backend which session the user looks at (focus).
//
// The other areas may also talk to the shell with window events, which it
// listens to: "kd:view" {view, arg}, "kd:panel-navigate" {view, item,
// path, scope, session}, "kd:thinking", "kd:quit" (a QuitResult).

import { getContext, setContext } from "svelte";
import type { AlertEvent, AppInfo, Backend, BootInfo, DesktopPicture, Level, Prefs, PrefsPatch, Project, QuitResult, UpdateInfo, UserTheme, WindowInfo } from "../../lib/contract";
import { DefaultKeys, defaultPrefs, newCommandId } from "../../lib/contract";
import { Session, Sessions } from "../../lib/session/store.svelte";
import { look } from "../../lib/ui/theme.svelte";
import { applyOwnTheme, ownID } from "../../lib/ui/owntheme";
import { folderName } from "../../lib/ui/format";
import { tidy } from "../../lib/ui/memory";
import { crashWords, sameFolder, sessionName } from "./session";

export type Platform = "windows" | "mac" | "linux";

/** The window's look for the backend's GOOS (before boot, the browser's
 * own): macOS is "mac", and every other system not Windows looks as Linux. */
export function platformOf(goos: string | undefined, userAgent: string): Platform {
  const p = goos ?? (userAgent.includes("Windows") ? "windows" : /Macintosh|Mac OS X/.test(userAgent) ? "darwin" : "linux");
  return p === "windows" ? "windows" : p === "darwin" ? "mac" : "linux";
}

export type View = "conversation" | "work" | "changes" | "sessions" | "pictures" | "settings";
export type PopoverName = "" | "options" | "attach" | "context" | "history" | "model" | "machine";
export type RightTab = "work" | "changes" | "pictures" | "session";

export interface Toast {
  id: number;
  level: Level;
  title: string;
  body?: string;
  action?: { label: string; run: () => void };
  session?: string;
}

export interface DialogButton {
  id: string;
  label: string;
  variant?: "primary" | "secondary" | "danger-solid" | "ghost";
}

/** A question the window asks (DialogHost draws the top one and calls answer). */
export interface Dialog {
  id: number;
  title: string;
  body?: string;
  buttons: DialogButton[];
  /** The button Esc and the scrim answer ("" when nothing). */
  cancel?: string;
  answer: (button: string) => void;
}

/** Where a view was asked to start (an item of the work view, a file of the changes view…). */
export interface Nav {
  item?: string;
  path?: string;
  scope?: "turn" | "earlier" | "session" | "uncommitted";
  session?: string;
  arg?: string;
}

export class App {
  readonly backend: Backend;
  readonly sessions: Sessions;
  info = $state<AppInfo | undefined>();
  prefs = $state<Prefs>(defaultPrefs());
  projects = $state<Project[]>([]);
  win = $state<WindowInfo>({ maximised: false, fullscreen: false, focused: true });
  update = $state<UpdateInfo | undefined>();
  /** No project was ever opened: the first run's welcome. */
  firstRun = $state(false);
  booted = $state(false);
  error = $state("");
  ui = $state({
    view: "conversation" as View,
    nav: {} as Nav,
    /** The command palette: "palette" (Ctrl K) or "commands" (Ctrl Shift P, starts at "/"). */
    palette: "" as "" | "palette" | "commands",
    /** The composer's popovers, the status bar's machine popover. */
    popover: "" as PopoverName,
    /** The output viewer drawer: a tool call of a session. */
    output: undefined as undefined | { session: string; item: string },
    /** The picture viewer over the conversation (a picture Kyro Cloud made, clicked in its row or a reopened
     * conversation's history): by its still's or GIF's SHA-256, and the picture alone for one the Pictures tab does
     * not list. The conversation stays as it is under it. */
    picture: undefined as undefined | { session: string; blob: string; alone?: DesktopPicture },
    find: false,
    help: false,
    /** Narrow windows: the right panel shows as a drawer. */
    drawer: false,
    /** A card (permission, question) docks in the composer's place (PromptHost sets it). */
    docked: false,
    /** The session whose title is being renamed in place. */
    rename: "",
    rightTab: "work" as RightTab,
    /** The start-up opening of the wordmark has played. */
    opened: false,
  });
  toasts = $state<Toast[]>([]);
  dialogs = $state<Dialog[]>([]);
  /** The window's size, for the narrow rules (5a). */
  width = $state(typeof window === "undefined" ? 1440 : window.innerWidth);
  focused = $state(typeof document === "undefined" ? true : document.hasFocus());
  hidden = $state(typeof document === "undefined" ? false : document.visibilityState === "hidden");
  /** The saved conversation each session was opened from (the rail lists it once). */
  openedFrom = $state<Record<string, string>>({});
  /** The time the thinking folds were last toggled with Ctrl T (they all follow it). */
  thinkingOpen = $state(false);

  private stops: (() => void)[] = [];
  private n = 0;
  private looked = "";
  private systemDark: MediaQueryList | undefined;
  private systemLess: MediaQueryList | undefined;

  constructor(backend: Backend) {
    this.backend = backend;
    this.sessions = new Sessions(backend);
  }

  get active(): Session | undefined {
    return this.sessions.active;
  }

  /** The window's look: Windows 11's title bar, a Mac's (the system's
   * traffic lights over the page's bar) or GNOME's header bar. */
  get platform(): Platform {
    return platformOf(this.info?.platform, typeof navigator === "undefined" ? "" : navigator.userAgent);
  }

  /** Listens to the backend and the window, then boots; call once. */
  async start(): Promise<void> {
    this.sessions.listen();
    const b = this.backend;
    this.stops.push(
      b.on("kd:prefs", (p) => {
        this.prefs = p;
        this.applyLook();
      }),
      b.on("kd:window", (w) => {
        this.win = w;
        if (w.closing) void this.askQuit(w.working ?? [], true);
      }),
      b.on("kd:update", (u) => (this.update = u)),
      b.on("kd:projects", () => void this.loadProjects()),
      b.on("kd:open", (o) => {
        if (o.session) this.show(o.session);
        else if (o.folder) void this.openFolder(o.folder);
      }),
      b.on("kd:alert", (a) => this.alerted(a)),
      b.on("kd:session", (e) => {
        if (e.what === "started" && !this.sessions.activeId) this.show(e.session);
        // the core is up now: tell it again that the user looks at it
        if (e.what === "ready" && e.session === this.looked) void this.backend.focus(e.session, true).catch(() => {});
        // Settings › Remote control › Remote control for new sessions
        if (e.what === "ready" && this.prefs.remoteNewSessions) {
          void this.backend.command(e.session, { type: "run_command", id: newCommandId(), name: "remote-control", args: "on" }).catch(() => {});
        }
        // an end the user did not choose (a crash) stays until closed, for a
        // session not on screen (the one on screen says it in its own bar);
        // a choice (Quit, /exit, the trust question's no) needs no toast
        const crash = e.what === "ended" ? crashWords(e.info.why) : "";
        if (crash && e.session !== this.sessions.activeId) {
          this.toast({ level: "error", title: "The session ended", body: crash, session: e.session, action: { label: "Open", run: () => this.show(e.session) } });
        }
        // closed (here or in another window): it leaves the list
        if (e.what === "ended" && e.info.why === "closed") this.forget(e.session);
        else if (e.what === "ended" || e.what === "changed") void this.loadProjects();
      }),
    );
    this.listenWindow();
    try {
      const boot = await b.boot();
      this.took(boot);
    } catch (e) {
      this.error = e instanceof Error ? e.message : String(e);
    }
    this.booted = true;
  }

  private took(boot: BootInfo): void {
    this.info = boot.app;
    this.prefs = boot.prefs;
    this.win = boot.window;
    this.projects = boot.projects ?? [];
    // the first run's wizard, unless the app was started with a folder or a
    // session to show (it then opens that, as any start does)
    this.firstRun = boot.firstRun && !boot.open?.session && !boot.open?.folder && !(boot.sessions ?? []).length;
    this.ui.rightTab = boot.prefs.rightTab ?? "work";
    this.applyLook();
    for (const info of boot.sessions ?? []) {
      if (this.sessions.get(info.id)) continue;
      const s = new Session(this.backend, info);
      this.sessions.list.push(s);
      // The session runs already (a reloaded page, another window, "Open in
      // its own window"): its transcript and state come as a snapshot.
      void s.send({ type: "desktop.resync" }).catch(() => {});
    }
    // A window opened on a session's work ("Open in its own window": ?view=work&session=s2).
    const route = new URLSearchParams(location.search);
    const routed = route.get("view") === "work" ? route.get("session") : null;
    if (routed && this.sessions.get(routed)) {
      this.show(routed);
      this.openView("work");
    } else if (boot.open?.session) this.show(boot.open.session);
    else if (boot.open?.folder) void this.openFolder(boot.open.folder);
    else if (this.sessions.list.length) this.show(this.sessions.list[0].id);
    else if (!this.firstRun) void this.startUp(boot.prefs.onStart);
  }

  /** The window's start after the first run (Settings › Behaviour › On
   * start, spec 8k): the last project's last conversation again, or a new
   * session there. No project yet, or the last one gone: the start view.
   * Reopen always asks the core to go on (-c), which starts a new
   * conversation when the folder has none: Boot's project list never waits
   * on the logs, so the one the user left (written to at its close) is not
   * in its recent list yet, and is the one -c finds. */
  private async startUp(how: Prefs["onStart"] | undefined): Promise<void> {
    const last = this.projects.filter((p) => !p.missing).reduce<Project | undefined>((a, p) => (!a || p.lastOpened > a.lastOpened ? p : a), undefined);
    if (!last) return;
    if (how !== "new") await this.openConversation(last.folder, "continue");
    else await this.openFolder(last.folder);
  }

  close(): void {
    this.stops.forEach((f) => f());
    this.stops = [];
    this.sessions.close();
  }

  // ---------------------------------------------------------------- look

  /** Theme, palette, motion, text size, density and platform on <html>. */
  applyLook(): void {
    const root = document.documentElement;
    const p = this.prefs;
    this.systemDark ??= matchMedia("(prefers-color-scheme: dark)");
    this.systemLess ??= matchMedia("(prefers-reduced-motion: reduce)");
    if (p.theme === "system") delete root.dataset.theme;
    else root.dataset.theme = p.theme;
    const resolved = p.theme === "system" ? (this.systemDark.matches ? "dark" : "light") : p.theme;
    root.dataset.resolved = resolved;
    look.resolved = resolved;
    this.applyPalette();
    root.dataset.density = p.density;
    // "off" is the Motion setting's third choice (the contract has full and
    // reduced; an "off" the backend keeps is honoured).
    const want = String(p.motion) as "full" | "reduced" | "off";
    const motion = want === "off" ? "off" : want === "reduced" || this.systemLess.matches ? "reduced" : "full";
    root.dataset.motion = motion;
    look.motion = motion;
    const size = Math.max(12, Math.min(20, p.fontSize || 14));
    root.style.setProperty("--kd-font-size", size + "px");
    root.style.setProperty("--conv-size", size + "px");
    root.style.setProperty("--conv-line", Math.round(size * 1.58) + "px");
    root.dataset.platform = this.platform;
  }

  /** Themes of the user's own and the plugins' (read when one is chosen,
   * or Settings › Appearance lists them). */
  themes = $state<UserTheme[] | undefined>();
  private themesRead?: Promise<void>;

  /** The palette on <html>: kyro, mono, ember, or "own" with the chosen
   * theme's roles in a style of its own (Kyro's while it is read, or when
   * it is gone). */
  private applyPalette(): void {
    const root = document.documentElement;
    const id = ownID(this.prefs.palette);
    if (!id) {
      applyOwnTheme(undefined);
      root.dataset.palette = this.prefs.palette;
      return;
    }
    const t = this.themes?.find((x) => x.id === id);
    if (t) {
      applyOwnTheme(t);
      root.dataset.palette = "own";
      return;
    }
    root.dataset.palette = "kyro";
    if (!this.themes) void this.loadThemes();
  }

  /** Reads the themes again (after an import or an edit) and draws the chosen one. */
  loadThemes(): Promise<void> {
    this.themesRead ??= this.backend
      .themes()
      .then((list) => {
        this.themes = list;
      })
      .catch(() => {
        this.themes = [];
      })
      .finally(() => {
        this.themesRead = undefined;
        this.applyPalette();
      });
    return this.themesRead;
  }

  setPrefs(patch: PrefsPatch): void {
    Object.assign(this.prefs, patch);
    this.applyLook();
    this.backend.setPrefs(patch).then(
      (all) => {
        this.prefs = all;
        this.applyLook();
      },
      (e) => this.toast({ level: "error", title: "The setting was not saved", body: String(e) }),
    );
  }

  // ---------------------------------------------------------------- window

  private listenWindow(): void {
    const resize = () => {
      // One read a frame at most while the user drags the window's edge.
      if (this.resizing) return;
      this.resizing = true;
      requestAnimationFrame(() => {
        this.resizing = false;
        this.width = window.innerWidth;
      });
    };
    const focus = () => {
      this.focused = true;
      this.lookAt();
    };
    const blur = () => {
      this.focused = false;
      this.lookAt();
    };
    const vis = () => {
      this.hidden = document.visibilityState === "hidden";
      if (this.hidden) {
        document.documentElement.dataset.hidden = "";
        tidy();
      } else delete document.documentElement.dataset.hidden;
      this.lookAt();
    };
    const theme = () => this.applyLook();
    const view = (e: Event) => {
      const d = (e as CustomEvent<{ view: string; arg?: string }>).detail;
      this.openView(d.view, { arg: d.arg });
    };
    const panel = (e: Event) => {
      const d = (e as CustomEvent<Nav & { view: string }>).detail;
      const { view: v, ...nav } = d;
      this.openView(v, nav);
    };
    const thinking = () => (this.thinkingOpen = !this.thinkingOpen);
    const quit = (e: Event) => {
      const d = (e as CustomEvent<QuitResult & { closing?: boolean }>).detail;
      void this.askQuit(d?.working ?? [], !!d?.closing);
    };
    window.addEventListener("resize", resize);
    window.addEventListener("focus", focus);
    window.addEventListener("blur", blur);
    document.addEventListener("visibilitychange", vis);
    window.addEventListener("kd:view", view);
    window.addEventListener("kd:panel-navigate", panel);
    window.addEventListener("kd:thinking", thinking);
    window.addEventListener("kd:quit", quit);
    this.systemDark = matchMedia("(prefers-color-scheme: dark)");
    this.systemLess = matchMedia("(prefers-reduced-motion: reduce)");
    this.systemDark.addEventListener("change", theme);
    this.systemLess.addEventListener("change", theme);
    this.stops.push(() => {
      window.removeEventListener("resize", resize);
      window.removeEventListener("focus", focus);
      window.removeEventListener("blur", blur);
      document.removeEventListener("visibilitychange", vis);
      window.removeEventListener("kd:view", view);
      window.removeEventListener("kd:panel-navigate", panel);
      window.removeEventListener("kd:thinking", thinking);
      window.removeEventListener("kd:quit", quit);
      this.systemDark?.removeEventListener("change", theme);
      this.systemLess?.removeEventListener("change", theme);
    });
  }
  private resizing = false;

  /** Tells the backend which session the user looks at: only the one on
   * screen, only while the window has the focus and is not hidden. */
  lookAt(): void {
    const id = this.focused && !this.hidden && this.ui.view !== "settings" ? (this.sessions.activeId ?? "") : "";
    if (id === this.looked) return;
    const before = this.looked;
    this.looked = id;
    // never a session closed meanwhile (the backend has no such session)
    const was = before ? this.sessions.get(before) : undefined;
    const now = id ? this.sessions.get(id) : undefined;
    if (was && was.info.state !== "ended") void this.backend.focus(before, false).catch(() => {});
    if (now && now.info.state !== "ended") void this.backend.focus(id, true).catch(() => {});
  }

  // ---------------------------------------------------------------- views

  /** Shows a session in the conversation view. */
  show(id: string): void {
    this.sessions.activeId = id;
    if (this.ui.view !== "conversation" && this.ui.view !== "work" && this.ui.view !== "changes") this.ui.view = "conversation";
    this.ui.output = undefined;
    this.ui.picture = undefined;
    this.ui.find = false;
    this.lookAt();
  }

  /** Opens a picture of a session's conversation in the viewer, over the conversation: among the session's pictures
   * (← →) when the Pictures tab lists it, else alone. Nothing under it changes (a song plays on, the place is kept). */
  openPicture(session: string, blob: string, alone?: DesktopPicture): void {
    this.ui.picture = { session, blob, alone };
  }

  openView(view: string, nav: Nav = {}): void {
    switch (view) {
      case "settings":
      case "keys":
        this.ui.nav = { arg: view === "keys" ? "keys" : nav.arg };
        this.ui.view = "settings";
        break;
      case "find":
        this.ui.view = "conversation";
        this.ui.find = true;
        break;
      case "help":
        this.ui.help = true;
        break;
      case "conversation":
      case "work":
      case "changes":
      case "sessions":
      case "pictures":
        this.ui.nav = nav;
        this.ui.view = this.ui.view === view && view !== "conversation" && !nav.item && !nav.path ? "conversation" : view;
        break;
    }
    this.lookAt();
  }

  /** Back to the conversation (Esc in a view). */
  back(): void {
    this.ui.view = "conversation";
    this.ui.nav = {};
    this.lookAt();
  }

  // ---------------------------------------------------------------- projects and sessions

  async loadProjects(): Promise<void> {
    try {
      this.projects = await this.backend.projects();
    } catch {
      // the rail keeps what it had
    }
  }

  /** The project the session on screen is in (or the newest). */
  get folder(): string {
    return this.active?.info.folder || this.active?.hello?.root || this.projects[0]?.folder || "";
  }

  /** The session Kyro's settings are read and changed through: the one on
   * screen while it runs, else another that runs in the same project
   * (Settings needs a running core; an ended row on screen is none). Never
   * one of another project while a project is on screen: its "this
   * project" rows (instructions, memory, rules, a shared MCP server) would
   * read and write that project's files. With none, the ended one on
   * screen: Settings offers to start a session in its project. With
   * nothing on screen, one of the newest project first, else any. */
  get settingsSession(): Session | undefined {
    const runs = (s: Session) => s.info.state !== "ended" && !s.bye;
    const a = this.active;
    if (a && runs(a)) return a;
    const live = this.sessions.list.filter(runs);
    const f = a ? a.info.folder || a.hello?.root : this.folder;
    const same = live.find((s) => sameFolder(s.info.folder || s.hello?.root, f));
    if (same || a) return same ?? a;
    return live[0];
  }

  /** Opens a folder (asks for one without it) in a new session; with stay
   * the view stays as it is (Settings), the new session the one on screen. */
  async openFolder(folder?: string, o: { stay?: boolean } = {}): Promise<void> {
    try {
      const f = folder || (await this.backend.pickFolder({ title: "Open a folder" }));
      if (!f) return;
      const info = await this.backend.openSession({ folder: f });
      this.adopt(info);
      if (o.stay) {
        this.sessions.activeId = info.id;
        this.lookAt();
      } else this.show(info.id);
      void this.loadProjects();
    } catch (e) {
      this.toast({ level: "error", title: "The folder did not open", body: e instanceof Error ? e.message : String(e) });
    }
  }

  /** A new session in a folder (the one on screen without one). */
  async newSession(folder = this.folder): Promise<void> {
    if (!folder) return this.openFolder();
    return this.openFolder(folder);
  }

  /** Opens a saved conversation (or shows the session it is open in). */
  async openConversation(folder: string, conversation: string, session?: string): Promise<void> {
    if (session && this.sessions.get(session)) return this.show(session);
    try {
      const info = await this.backend.openSession({ folder, conversation });
      if (conversation !== "continue" && conversation !== "new") this.openedFrom[info.id] = conversation;
      this.adopt(info);
      this.show(info.id);
    } catch (e) {
      this.toast({ level: "error", title: "The conversation did not open", body: e instanceof Error ? e.message : String(e) });
    }
  }

  /** An ended session opened again in its place: its conversation in a
   * new session (a click on its row, its bar's "Open it again"), and the
   * ended one leaves the list. With no conversation known (it ended before
   * it had one), a new session in its folder: never another session's
   * newest conversation (-c). */
  async reopen(s: Session): Promise<void> {
    const folder = s.info.folder || s.hello?.root || this.folder;
    const conversation = s.t.state.desktop?.conversation || s.info.conversation;
    // once at a time: a double-click on an ended row is two clicks, and two
    // sessions could open the same conversation (one of them as a copy)
    if (!folder || this.reopening.has(s.id)) return;
    this.reopening.add(s.id);
    try {
      const info = await this.backend.openSession(conversation ? { folder, conversation } : { folder });
      if (conversation) this.openedFrom[info.id] = conversation;
      this.adopt(info);
      this.show(info.id);
      this.forget(s.id);
    } catch (e) {
      this.toast({ level: "error", title: "The conversation did not open", body: e instanceof Error ? e.message : String(e) });
    } finally {
      this.reopening.delete(s.id);
    }
  }
  private reopening = new Set<string>();

  private adopt(info: import("../../lib/contract").SessionInfo): void {
    if (!this.sessions.get(info.id)) this.sessions.list.push(new Session(this.backend, info));
  }

  /** Ends a session as /exit; asks first while it works. */
  async closeSession(id: string): Promise<void> {
    const s = this.sessions.get(id);
    if (!s) return;
    if (s.info.state === "ended") {
      this.forget(id);
      return;
    }
    let r = await this.backend.closeSession(id, false).catch(() => ({ closed: false, working: false }));
    if (!r.closed && r.working) {
      const a = await this.ask({
        title: "Close this session?",
        body: `Kyro is working in “${this.title(s)}”. Closing stops it.`,
        buttons: [
          { id: "keep", label: "Keep working", variant: "secondary" },
          { id: "close", label: "Close it", variant: "danger-solid" },
        ],
        cancel: "keep",
      });
      if (a !== "close") return;
      r = await this.backend.closeSession(id, true);
    }
    this.forget(id);
  }

  /** Takes a closed session off the list for good (Sessions.forget: its
   * core's last frames and its end, which come later, are dropped), and its
   * toasts with it: a crash's "Open" would show a session no longer there
   * (the window's "No session" while others run). */
  private forget(id: string): void {
    this.sessions.forget(id);
    for (const t of this.toasts) if (t.session === id) this.dismiss(t.id);
    this.lookAt();
    void this.loadProjects();
  }

  /** A session's name as the rail and the header show it: a session
   * started with a command is named for what follows it ("/goal a hello
   * file exists" is "A hello file exists"; design boards Plan, Goal). */
  title(s: Session | undefined): string {
    if (!s) return "";
    return sessionName(s.status?.title, s.t.state.commands) || "New session";
  }

  projectName(s: Session | undefined): string {
    return folderName(s?.info.folder || s?.status?.folder || s?.hello?.root);
  }

  // ---------------------------------------------------------------- commands

  /** Runs a slash command in the session on screen; says a refusal as a toast. */
  async run(name: string, args = "", s = this.active): Promise<void> {
    if (!s) return;
    const ack = await s.send({ type: "run_command", name, args }).catch((e) => ({ status: "refused", message: String(e) }) as const);
    if (ack.status === "refused") this.toast({ level: "warn", title: ack.message || "Kyro did not run that." });
  }

  async setControl(name: string, value: unknown, s = this.active): Promise<void> {
    if (!s) return;
    const ack = await s.send({ type: "set_control", name, value }).catch((e) => ({ status: "refused", message: String(e) }) as const);
    if (ack.status === "refused") this.toast({ level: "warn", title: ack.message || "That did not change." });
  }

  /** Shift Tab: the next permission mode. */
  cycleMode(s = this.active): void {
    const ctl = s?.t.state.controls?.find((c) => c.name === "mode");
    const order = ctl?.options?.map((o) => o.value) ?? ["ask", "auto", "bypass"];
    const cur = String(ctl?.value ?? s?.status?.mode ?? "ask");
    const next = order[(order.indexOf(cur) + 1) % order.length];
    void this.setControl("mode", next, s);
  }

  async copy(text: string, what = ""): Promise<void> {
    try {
      await this.backend.clipboardWrite(text);
      // a trailing newline ends the last line, it is not one more ("5\n" is 1 line)
      const lines = text ? text.replace(/\r?\n$/, "").split("\n").length : 0;
      this.toast({ level: "ok", title: what || `Copied ${lines} line${lines === 1 ? "" : "s"}` });
    } catch (e) {
      this.toast({ level: "error", title: "Nothing was copied", body: String(e) });
    }
  }

  /** /copy's forms: "" the last reply, "2", "code", "code 2". */
  async copyFrom(args = "", s = this.active): Promise<void> {
    if (!s) return;
    const ack = await s.send({ type: "desktop.copy", args });
    const text = (ack.result as { text?: string } | undefined)?.text;
    if (ack.status === "refused" || !text) {
      this.toast({ level: "info", title: ack.message || "Nothing to copy yet." });
      return;
    }
    await this.copy(text, args.startsWith("code") ? `Copied code block${args.length > 4 ? " " + args.slice(5) : ""}` : "");
  }

  openExternal(url: string): void {
    if (!/^(https?:|mailto:)/i.test(url)) return;
    void this.backend.openExternal(url).catch(() => {});
  }

  openPath(path: string, how: "default" | "editor" | "reveal" = "editor", line?: number): void {
    void this.backend.openPath({ path, how, line, root: this.folder }).catch((e) => this.toast({ level: "error", title: "It did not open", body: String(e) }));
  }

  // ---------------------------------------------------------------- toasts, dialogs, alerts

  toast(t: Omit<Toast, "id">): number {
    const toast: Toast = { ...t, id: ++this.n };
    this.toasts = [...this.toasts.slice(-2), toast];
    // Info and ok go after 5 s; warnings and errors stay until closed.
    this.holdToast(toast.id, false);
    return toast.id;
  }

  dismiss(id: number): void {
    clearTimeout(this.toastTimers.get(id));
    this.toastTimers.delete(id);
    this.toasts = this.toasts.filter((t) => t.id !== id);
  }

  private toastTimers = new Map<number, ReturnType<typeof setTimeout>>();

  /** An info or ok toast waits while the pointer or the focus is on it (its
   * Open stays under the pointer), and goes 5 s after they leave. */
  holdToast(id: number, held: boolean): void {
    const t = this.toasts.find((x) => x.id === id);
    if (!t || (t.level !== "info" && t.level !== "ok")) return;
    clearTimeout(this.toastTimers.get(id));
    this.toastTimers.delete(id);
    if (!held) this.toastTimers.set(id, setTimeout(() => this.dismiss(id), 5000));
  }


  /** Asks a question in a dialog; resolves with the button's id (the cancel one on Esc). */
  ask(d: Omit<Dialog, "id" | "answer">): Promise<string> {
    return new Promise((resolve) => {
      const id = ++this.n;
      this.dialogs = [
        ...this.dialogs,
        {
          ...d,
          id,
          answer: (button) => {
            this.dialogs = this.dialogs.filter((x) => x.id !== id);
            resolve(button);
          },
        },
      ];
    });
  }

  private alerted(a: AlertEvent): void {
    // The system notification is the backend's; inside the window a toast
    // says it when the session is not the one on screen. An error, or a goal
    // that stopped short, stays until closed; the rest go after 5 s.
    if (a.session === this.sessions.activeId && this.focused) return;
    this.toast({ level: alertLevel(a.title), title: a.title, body: a.body, session: a.session, action: { label: "Open", run: () => this.show(a.session) } });
  }

  /** Quitting while sessions work asks first. */
  async quit(): Promise<void> {
    const r = await this.backend.quit(false).catch(() => ({ quitting: false, working: [] }) as QuitResult);
    if (!r.quitting) await this.askQuit(r.working);
  }

  private asking = false;
  /** "Quit Kyro Desktop?" (design spec 8h: Keep working · Quit). Asked by
   * the window's close button (closing, the "Ask" of Settings › Closing
   * while Kyro works), it also offers to keep working in the background,
   * apart on the left. */
  private async askQuit(working: { id: string }[], closing = false): Promise<void> {
    if (this.asking) return;
    this.asking = true;
    const s = this.sessions.get(working[0]?.id ?? "");
    const live = s?.t.state.live?.working?.text ?? "";
    // "Working" says nothing more than "Kyro is working"
    const doing = /^working\b/i.test(live.trim()) ? "" : live;
    const jobs: string[] = [];
    for (const w of working) {
      for (const it of this.sessions.get(w.id)?.t.items ?? []) {
        const f = it.fields as { state?: string; label?: string };
        if (it.kind === "job" && f.state === "running") jobs.push(it.id.replace(/^job/, "job "));
      }
    }
    const stops = jobs.length ? `, and ${jobs.join(", ")} ${jobs.length > 1 ? "stop" : "stops"} too` : "";
    const a = await this.ask({
      title: "Quit Kyro Desktop?",
      body: `Kyro is working${doing ? ": " + doing : ""}${working.length > 1 ? ` (${working.length} sessions)` : ""}. Quitting stops ${working.length > 1 ? "them" : "it"}${stops}.`,
      buttons: [
        ...(closing ? [{ id: "background", label: "Keep working in the background", variant: "ghost" as const }] : []),
        { id: "keep", label: "Keep working", variant: "secondary" },
        { id: "quit", label: "Quit", variant: "danger-solid" },
      ],
      cancel: "keep",
    });
    this.asking = false;
    if (a === "quit") await this.backend.quit(true);
    else if (a === "background") await this.backend.window("hide");
  }

  /** The keys of an action: the user's, else the default. */
  keys(action: string): string {
    return this.prefs.keys?.[action] || DefaultKeys[action] || "";
  }
}

/** A session's call as a toast's level, by the engine's titles (notify.go,
 * goal.go): "Kyro stopped on an error · …", "Goal blocked · …". */
export function alertLevel(title: string): Level {
  if (/^Kyro stopped on an error\b/.test(title)) return "error";
  if (/^Goal (blocked|not met|paused)\b/.test(title)) return "warn";
  if (/^(Goal met|Kyro finished)\b/.test(title)) return "ok";
  return "info";
}

const key = Symbol("kd-app");
let current: App | undefined;

export function setApp(app: App): void {
  current = app;
  setContext(key, app);
}

/** The window's state (inside components; outside, the one App.svelte made). */
export function getApp(): App {
  try {
    return (getContext(key) as App | undefined) ?? current!;
  } catch {
    return current!;
  }
}
