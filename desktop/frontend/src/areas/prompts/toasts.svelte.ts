// In-app toasts (design spec 4 Toast, 8i): bottom right, at most three,
// newest at the bottom; info and ok go after 5 s, warnings, errors and
// limits stay until closed. Any area calls toast(): with the shell there,
// it is the shell's list (getApp().toast), which ToastHost draws.

import { shell } from "./app";

export type ToastLevel = "info" | "ok" | "warn" | "error" | "limit";

export interface ToastAction {
  label: string;
  run: () => void;
  /** The cyan button (Restart to use it); else a quiet one. */
  primary?: boolean;
}

export interface Toast {
  id: number;
  level: ToastLevel;
  title: string;
  body?: string;
  actions?: ToastAction[];
  /** Stays until closed whatever its level. */
  sticky?: boolean;
  /** Leaving: its exit runs, then it goes. */
  leaving?: boolean;
}

export const toasts = $state<{ list: Toast[] }>({ list: [] });

const timers = new Map<number, ReturnType<typeof setTimeout>>();
let next = 0;
const lasts = 5000;
const leave = 160;

/** Shows a toast; returns its id (closeToast takes it). */
export function toast(t: Omit<Toast, "id" | "leaving">): number {
  const app = shell();
  if (app) return app.toast({ level: t.level, title: t.title, body: t.body, action: t.actions?.[0] });
  const id = ++next;
  toasts.list.push({ ...t, id });
  while (toasts.list.filter((x) => !x.leaving).length > 3) {
    const oldest = toasts.list.find((x) => !x.leaving);
    if (!oldest) break;
    closeToast(oldest.id, true);
  }
  if (!t.sticky && (t.level === "info" || t.level === "ok")) timers.set(id, setTimeout(() => closeToast(id), lasts));
  return id;
}

/** Closes a toast (its exit first, unless now). */
export function closeToast(id: number, now = false): void {
  const app = shell();
  if (app && app.toasts.some((x) => x.id === id)) {
    app.dismiss(id);
    return;
  }
  const tm = timers.get(id);
  if (tm) clearTimeout(tm);
  timers.delete(id);
  const t = toasts.list.find((x) => x.id === id);
  if (!t) return;
  if (now || reducedMotion()) {
    toasts.list = toasts.list.filter((x) => x.id !== id);
    return;
  }
  t.leaving = true;
  setTimeout(() => (toasts.list = toasts.list.filter((x) => x.id !== id)), leave);
}

/** Holds a toast's timer while the pointer or focus is on it. */
export function holdToast(id: number, held: boolean): void {
  const app = shell();
  if (app && app.toasts.some((x) => x.id === id)) {
    app.holdToast?.(id, held);
    return;
  }
  const t = toasts.list.find((x) => x.id === id);
  if (!t || t.sticky || !(t.level === "info" || t.level === "ok")) return;
  const tm = timers.get(id);
  if (tm) clearTimeout(tm);
  timers.delete(id);
  if (!held) timers.set(id, setTimeout(() => closeToast(id), lasts));
}

function reducedMotion(): boolean {
  if (typeof document === "undefined") return true;
  const m = document.documentElement.dataset.motion;
  return m === "off" || (typeof matchMedia !== "undefined" && matchMedia("(prefers-reduced-motion: reduce)").matches);
}
