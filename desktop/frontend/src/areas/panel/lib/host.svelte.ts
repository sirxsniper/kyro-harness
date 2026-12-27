// What the panel needs of the app around it: the backend (files, clipboard,
// saved conversations), a way to show another view, and short messages
// ("Copied the report"). The shell sets them with setPanelHost(); without
// it the views use the window's state (getApp) and announce view changes as
// a window event ("kd:panel-navigate") the shell listens to.

import type { Backend, Level } from "../../../lib/contract";
import { getApp } from "../../shell/app.svelte";

/** The right panel's tabs. */
export type PanelTab = "work" | "changes" | "pictures" | "session";

/** The views the panel's links lead to. */
export type PanelView = "conversation" | "work" | "changes" | "pictures" | "sessions";

export interface NavigateOptions {
  /** work: the item to show (job1, run2, the workflow's id, "tasks"). */
  item?: string;
  /** changes: the file to show first, and the scope. */
  path?: string;
  scope?: "turn" | "earlier" | "session" | "uncommitted";
  /** sessions: the session to select. */
  session?: string;
}

export interface Toast {
  id: number;
  title: string;
  body?: string;
  level: Level;
  action?: { label: string; run: () => void };
}

export interface PanelHost {
  backend?: Backend;
  navigate?: (view: PanelView, opts?: NavigateOptions) => void;
  /** The window's toasts (bottom right, above the status bar); else each view shows its own. */
  toast?: (t: { level: Level; title: string; body?: string; action?: { label: string; run: () => void } }) => void;
}

let host: PanelHost = {};

/** The shell's hooks (call once at start). */
export function setPanelHost(h: PanelHost): void {
  host = { ...host, ...h };
}

/** The window's state, when its shell made one. */
function app(): ReturnType<typeof getApp> | undefined {
  try {
    return getApp();
  } catch {
    return undefined;
  }
}

/** The backend: the one setPanelHost gave, else the window's. */
export async function getBackend(): Promise<Backend> {
  const b = host.backend ?? app()?.backend;
  if (!b) throw new Error("The window is not ready yet.");
  return b;
}

/** Shows another view: the shell's navigate, else a window event it may listen to. */
export function navigate(view: PanelView, opts: NavigateOptions = {}): void {
  if (host.navigate) {
    host.navigate(view, opts);
    return;
  }
  window.dispatchEvent(new CustomEvent("kd:panel-navigate", { detail: { view, ...opts } }));
}

/** The window's toasts when the app has them (its shell made one). */
function windowToast(): PanelHost["toast"] {
  if (host.toast) return host.toast;
  const a = app();
  return a ? (t) => a.toast(t) : undefined;
}

/** The short messages a view shows: the window's toasts, or its own at its
 * bottom right (at most 3) when it runs on its own. */
export class Toasts {
  list = $state<Toast[]>([]);
  private n = 0;

  show(t: Omit<Toast, "id" | "level"> & { level?: Level }): void {
    const win = windowToast();
    if (win) {
      win({ level: "info", ...t });
      return;
    }
    const toast: Toast = { level: "info", ...t, id: ++this.n };
    this.list = [...this.list.slice(-2), toast];
    // Info and ok go after 5 s; a warning or an error stays until closed.
    if (toast.level === "info" || toast.level === "ok") setTimeout(() => this.close(toast.id), 5000);
  }

  close(id: number): void {
    this.list = this.list.filter((t) => t.id !== id);
  }
}

/** Copies text to the clipboard through the backend; says what it copied. */
export async function copyText(text: string, what: string, toasts: Toasts): Promise<void> {
  if (!text) {
    toasts.show({ title: "Nothing to copy yet." });
    return;
  }
  try {
    const b = await getBackend();
    await b.clipboardWrite(text);
    // "Copied the report (12 lines)"; one line (a path) needs no count.
    const lines = text.split("\n").length;
    toasts.show({ title: lines > 1 ? `Copied ${what} (${lines} lines)` : `Copied ${what}`, level: "ok" });
  } catch (e) {
    toasts.show({ title: "Could not copy", body: String(e), level: "error" });
  }
}

/** Opens a file (in the editor at a line, or with its app, or shown in Explorer). */
export async function openFile(path: string, how: "default" | "editor" | "reveal", root?: string, line?: number, toasts?: Toasts): Promise<void> {
  try {
    const b = await getBackend();
    await b.openPath({ path, how, root, line });
  } catch (e) {
    toasts?.show({ title: "Could not open it", body: String(e), level: "error" });
  }
}
