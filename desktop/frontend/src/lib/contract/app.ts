// The app and the window: desktop/internal/api/app.go, field for field.

export interface BootInfo {
  app: AppInfo;
  prefs: Prefs;
  window: WindowInfo;
  projects: Project[];
  sessions: SessionInfo[];
  /** No project was ever opened: show the welcome (choose a folder, offer the import). */
  firstRun: boolean;
  /** A folder or session to show at once (empty fields: none). */
  open: OpenEvent;
}

export interface AppInfo {
  name: string; // "Kyro Desktop"
  version: string;
  coreVersion: string;
  platform: "windows" | "linux" | "darwin" | string;
  home: string;
  dev: boolean;
  isolated: boolean;
  /** The portable app (its build, or "portable" beside it): it never updates itself. */
  portable: boolean;
  /** The browser screenshots use when prefs.browser names none, found as the engine looks for it ("": none). */
  browser?: string;
}

export type Theme = "system" | "dark" | "light";
/** kyro, mono or ember, or own:<id>: a theme of the user's own or a plugin's (UserTheme). */
export type Palette = "kyro" | "mono" | "ember" | `own:${string}`;

/** A theme of the user's own or a plugin's (Settings › Appearance › Your
 * own…): the window's roles (its CSS tokens without the leading --) in
 * dark and in light; a role left out keeps Kyro's colour. */
export interface UserTheme {
  id: string;
  name: string;
  description?: string;
  /** The plugin that brings it ("" or absent: the user's own). */
  from?: string;
  dark: Record<string, string>;
  light: Record<string, string>;
}
export type Motion = "full" | "reduced" | "off";
export type Density = "comfortable" | "compact";
export type ThinkingShow = "collapsed" | "full" | "hidden";
export type NotifyWhen = "background" | "always" | "never";
export type CloseWhileWorking = "ask" | "background" | "stop";
export type RightTab = "work" | "changes" | "pictures" | "session";
export type UpdateMode = "notify" | "auto" | "off";
export type OnStart = "reopen" | "new";
export type PictureSize = "small" | "medium" | "large";

export interface Prefs {
  theme: Theme;
  palette: Palette;
  motion: Motion;
  /** The conversation's text size in px, 12-20. */
  fontSize: number;
  density: Density;
  thinking: ThinkingShow;
  notify: NotifyWhen;
  closeWhileWorking: CloseWhileWorking;
  /** End a session nobody looks at after this many idle minutes (0: never). */
  idleSessionMinutes: number;
  sidebar: boolean;
  rightPanel: boolean;
  rightTab: RightTab;
  sidebarWidth: number;
  rightWidth: number;
  /** The window's key bindings: action -> keys; missing ones take DefaultKeys. */
  keys: Record<string, string>;
  /** Command that opens a file at a line, with {file} and {line} ("" finds one). */
  editor: string;
  /** A newer Kyro Desktop: notify (tell me), auto (download it, install it when the app quits), off (look only when asked). */
  updates: UpdateMode;
  /** What the window shows when it starts: the last session again, or a new one in the last project. */
  onStart: OnStart;
  /** The browser screenshots use, a program's path ("": the one Kyro finds); sessions get it as KYRO_BROWSER. */
  browser: string;
  /** Pictures show in the conversation (else a line of text each), at this size. */
  pictures: boolean;
  pictureSize: PictureSize;
  /** The taskbar button shows Kyro working and waiting for you. */
  taskbarProgress: boolean;
  /** Remote control turned on in each new session once it is ready. */
  remoteNewSessions: boolean;
  /** How the Kyro console lists this computer ("": the engine's own); sessions get it as KYRO_DEVICE_NAME. */
  deviceName: string;
  window: WindowPlace;
  importDeclined: boolean;
}

export type PrefsPatch = Partial<Omit<Prefs, "window" | "importDeclined">>;

export interface WindowPlace {
  x: number;
  y: number;
  width: number;
  height: number;
  maximised: boolean;
  known: boolean;
}

export interface WindowInfo {
  maximised: boolean;
  fullscreen: boolean;
  focused: boolean;
  /** "main", or "window-2"… for another window. */
  name?: string;
  /** The close button (or Alt F4) was pressed on the last window while
   * sessions work and prefs.closeWhileWorking is "ask": ask "Quit anyway?
   * Kyro is working in …", then quit(true), or window("hide") to keep them
   * working in the background (a tray icon shows the window again). */
  closing?: boolean;
  working?: import("./sessions").SessionInfo[];
}

/** work:<session>: another window showing that session's work view ("Open in its own window"). */
export type WindowAction = "minimise" | "maximise" | "restore" | "toggle" | "close" | "hide" | "fullscreen" | "new" | `work:${string}` | "devtools";

export interface QuitResult {
  quitting: boolean;
  /** The sessions that work or wait (when not quitting): ask the user. */
  working: SessionInfo[];
}

export interface OpenPathRequest {
  path: string;
  how: "default" | "editor" | "reveal";
  line?: number;
  /** The session's folder a relative path is in. */
  root?: string;
}

export interface PickRequest {
  title?: string;
  directory?: string;
  filename?: string;
  filters?: FileFilter[];
  multiple?: boolean;
}

/** A file of the session to save a copy of (saveBlob): its SHA-256 in the blob cache and the name the dialog suggests. */
export interface SaveBlobRequest {
  blob: string;
  name: string;
}

export interface FileFilter {
  name: string;
  pattern: string; // "*.png;*.jpg"
}

export interface UpdateInfo {
  current: string;
  latest?: string;
  available: boolean;
  state: "idle" | "checking" | "downloading" | "ready" | "failed" | "off";
  progress?: number;
  notes?: string;
  error?: string;
  url?: string;
}

/** The window's key bindings before any change (desktop/internal/api/app.go
 * DefaultKeys): the design spec's table. Ctrl+O is the tool output (as in
 * the terminal), Ctrl+Shift+O opens a folder. */
export const DefaultKeys: Record<string, string> = {
  send: "Enter",
  newline: "Shift+Enter",
  afterTurn: "Tab",
  takeBack: "Alt+ArrowUp",
  stop: "Escape",
  rewind: "Escape Escape",
  answerNow: "Ctrl+S",
  mode: "Shift+Tab",
  palette: "Ctrl+K",
  commands: "Ctrl+Shift+P",
  newSession: "Ctrl+N",
  newWindow: "Ctrl+Shift+N",
  openFolder: "Ctrl+Shift+O",
  toolOutput: "Ctrl+O",
  settings: "Ctrl+,",
  options: "Ctrl+.",
  attach: "Ctrl+U",
  context: "Ctrl+I",
  workView: "Ctrl+E",
  changes: "Ctrl+D",
  sessions: "Ctrl+H",
  search: "Ctrl+F",
  history: "Ctrl+R",
  sidebar: "Ctrl+B",
  rightPanel: "Ctrl+Alt+B",
  rightTab1: "Ctrl+1",
  rightTab2: "Ctrl+2",
  rightTab3: "Ctrl+3",
  rightTab4: "Ctrl+4",
  rename: "F2",
  help: "Ctrl+/",
  quit: "Ctrl+Q",
  editor: "Ctrl+G",
  thinking: "Ctrl+T",
  pastePicture: "Ctrl+V",
  prevMessage: "Ctrl+ArrowUp",
  nextMessage: "Ctrl+ArrowDown",
  undo: "Ctrl+Z",
  redo: "Ctrl+Y",
  copyLastReply: "Ctrl+Shift+C",
};

export function defaultPrefs(): Prefs {
  return {
    theme: "system",
    palette: "kyro",
    motion: "full",
    fontSize: 14,
    density: "comfortable",
    thinking: "collapsed",
    notify: "background",
    closeWhileWorking: "ask",
    idleSessionMinutes: 30,
    sidebar: true,
    rightPanel: true,
    rightTab: "work",
    sidebarWidth: 264,
    rightWidth: 340,
    keys: {},
    editor: "",
    updates: "notify",
    onStart: "reopen",
    browser: "",
    pictures: true,
    pictureSize: "medium",
    taskbarProgress: true,
    remoteNewSessions: false,
    deviceName: "",
    window: { x: 0, y: 0, width: 0, height: 0, maximised: false, known: false },
    importDeclined: false,
  };
}

import type { Project } from "./projects";
import type { SessionInfo, OpenEvent } from "./sessions";
