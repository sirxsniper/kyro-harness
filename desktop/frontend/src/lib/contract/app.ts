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
}

export type Theme = "system" | "dark" | "light";
export type Palette = "kyro" | "mono" | "ember";
export type Motion = "full" | "reduced";
export type Density = "comfortable" | "compact";
export type ThinkingShow = "collapsed" | "full" | "hidden";
export type NotifyWhen = "background" | "always" | "never";
export type CloseWhileWorking = "ask" | "background" | "stop";
export type RightTab = "work" | "changes" | "pictures";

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
}

export type WindowAction = "minimise" | "maximise" | "restore" | "toggle" | "close" | "fullscreen" | "devtools";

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

/** The window's key bindings before any change (desktop/internal/api/app.go DefaultKeys). */
export const DefaultKeys: Record<string, string> = {
  send: "Enter",
  newline: "Shift+Enter",
  afterTurn: "Tab",
  takeBack: "Alt+ArrowUp",
  stop: "Escape",
  answerNow: "Ctrl+S",
  mode: "Shift+Tab",
  palette: "Ctrl+K",
  commands: "Ctrl+Shift+P",
  newSession: "Ctrl+N",
  openFolder: "Ctrl+O",
  settings: "Ctrl+,",
  search: "Ctrl+F",
  history: "Ctrl+R",
  sidebar: "Ctrl+B",
  rightPanel: "Ctrl+J",
  workView: "Ctrl+Shift+W",
  diff: "Ctrl+Shift+D",
  thinking: "Ctrl+T",
  model: "Ctrl+M",
  rewind: "Ctrl+Shift+Z",
  nextSession: "Ctrl+Tab",
  prevSession: "Ctrl+Shift+Tab",
  closeSession: "Ctrl+W",
  zoomIn: "Ctrl+=",
  zoomOut: "Ctrl+-",
  zoomReset: "Ctrl+0",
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
    window: { x: 0, y: 0, width: 0, height: 0, maximised: false, known: false },
    importDeclined: false,
  };
}

import type { Project } from "./projects";
import type { SessionInfo, OpenEvent } from "./sessions";
