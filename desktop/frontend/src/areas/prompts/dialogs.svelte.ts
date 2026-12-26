// The window's own dialogs (design spec 8h), one at a time: a question the
// window asks before it acts (confirmDialog), quitting while Kyro works,
// running a task in the background, the code map drawer. DialogHost draws
// the newest; any area opens one with these functions. With the shell
// there, questions and quitting are the shell's (getApp().ask, its kd:quit
// event), which DialogHost draws too.

import type { Mode, SessionInfo } from "../../lib/contract";
import { shell } from "./app";

export interface ConfirmButton {
  label: string;
  /** What confirmDialog resolves with when it is pressed. */
  value: string;
  style?: "primary" | "secondary" | "danger" | "ghost";
}

export interface ConfirmOptions {
  title: string;
  body?: string;
  /** Buttons left to right; the primary one last (Windows and GNOME). */
  buttons: ConfirmButton[];
  /** What Esc or the scrim resolves with. */
  cancel?: string;
}

export type Dialog =
  | ({ id: number; kind: "confirm"; resolve: (v: string) => void } & ConfirmOptions)
  | { id: number; kind: "quit"; working: SessionInfo[] }
  | { id: number; kind: "background"; folder: string; mode: Mode; task: string }
  | { id: number; kind: "codemap"; session: string; focus: string };

export const dialogs = $state<{ list: Dialog[] }>({ list: [] });

let next = 0;

type DistOmit<T, K extends PropertyKey> = T extends unknown ? Omit<T, K> : never;

function push(d: DistOmit<Dialog, "id">): number {
  const id = ++next;
  dialogs.list.push({ ...d, id } as Dialog);
  return id;
}

export function closeDialog(id: number): void {
  const d = dialogs.list.find((x) => x.id === id);
  dialogs.list = dialogs.list.filter((x) => x.id !== id);
  if (d?.kind === "confirm") d.resolve(d.cancel ?? "");
}

/** Asks in a dialog; resolves with the pressed button's value (cancel's on Esc). */
export function confirmDialog(o: ConfirmOptions): Promise<string> {
  const app = shell();
  if (app) {
    const variant = (b: ConfirmButton) => (b.style === "danger" ? "danger-solid" : (b.style ?? "secondary"));
    return app.ask({ title: o.title, body: o.body, buttons: o.buttons.map((b) => ({ id: b.value, label: b.label, variant: variant(b) })), cancel: o.cancel });
  }
  return new Promise((resolve) => {
    push({ kind: "confirm", ...o, resolve });
  });
}

/** Resolves a confirm dialog with a value and closes it. */
export function answerDialog(id: number, value: string): void {
  const d = dialogs.list.find((x) => x.id === id);
  dialogs.list = dialogs.list.filter((x) => x.id !== id);
  if (d?.kind === "confirm") d.resolve(value);
}

/** "Quit Kyro Desktop?" for the sessions that work (quit(false) refused,
 * or the last window's close while they work). */
export function askQuit(working: SessionInfo[]): void {
  if (shell()) {
    window.dispatchEvent(new CustomEvent("kd:quit", { detail: { quitting: false, working } }));
    return;
  }
  if (dialogs.list.some((d) => d.kind === "quit")) return;
  push({ kind: "quit", working });
}

/** "Run a task in the background" in a folder. */
export function openBackgroundTask(folder: string, task = "", mode: Mode = "auto"): void {
  push({ kind: "background", folder, mode, task });
}

/** The code map of a session's project (/repomap) in a drawer. */
export function openCodeMap(session: string, focus = ""): void {
  const open = dialogs.list.find((d) => d.kind === "codemap");
  if (open) closeDialog(open.id);
  push({ kind: "codemap", session, focus });
}
