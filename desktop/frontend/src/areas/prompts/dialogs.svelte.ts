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
  | { id: number; kind: "quit"; working: SessionInfo[]; closing?: boolean }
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
 * or the last window's close while they work: closing, which also offers
 * to keep working in the background). */
export function askQuit(working: SessionInfo[], closing = false): void {
  if (shell()) {
    window.dispatchEvent(new CustomEvent("kd:quit", { detail: { quitting: false, working, closing } }));
    return;
  }
  if (dialogs.list.some((d) => d.kind === "quit")) return;
  push({ kind: "quit", working, closing });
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

/** The design's questions in their exact words (8h); each resolves true for
 * the button that goes ahead. */
export const asks = {
  /** Sending a new goal while one is set. */
  replaceGoal: (current: string) =>
    confirmDialog({
      title: "Replace the goal?",
      body: `A goal is set already: “${current}”. Replace it with this one? The current goal and its workflow stop.`,
      buttons: [
        { label: "Keep the current goal", value: "keep" },
        { label: "Replace it", value: "go", style: "primary" },
      ],
      cancel: "keep",
    }).then((v) => v === "go"),
  /** Settings › Models and servers › a server's menu › Remove this server. */
  removeServer: (name: string, inUse: boolean) =>
    confirmDialog({
      title: `Remove ${name}?`,
      body: `${inUse ? "It holds the model in use. " : ""}Its Kyro account sign-in, if it has one, ends on the console too, and its key is deleted from this computer unless another server uses it.`,
      buttons: [
        { label: "Keep it", value: "keep" },
        { label: "Remove it", value: "go", style: "danger" },
      ],
      cancel: "keep",
    }).then((v) => v === "go"),
  /** The sessions view's Delete on a conversation not open. */
  deleteSession: (title: string) =>
    confirmDialog({
      title: `Delete “${title}”?`,
      body: "It cannot be opened again.",
      buttons: [
        { label: "Keep it", value: "keep" },
        { label: "Delete it", value: "go", style: "danger" },
      ],
      cancel: "keep",
    }).then((v) => v === "go"),
  /** Opening a conversation another Kyro Desktop window has open. */
  openCopy: (title: string) =>
    confirmDialog({
      title: "This session is open in another window",
      body: `Go on in a copy? “${title}” stays as it is in the other window.`,
      buttons: [
        { label: "Cancel", value: "keep" },
        { label: "Open a copy", value: "go", style: "primary" },
      ],
      cancel: "keep",
    }).then((v) => v === "go"),
  /** /worktree new: the session saves and closes, a new one goes on in the worktree. */
  newWorktree: (branch: string, uncommitted: number) =>
    confirmDialog({
      title: "Go on in a new worktree?",
      body: `This session saves and closes; a new one goes on in ${branch}, from a copy of the conversation.${uncommitted ? ` ${uncommitted} ${uncommitted === 1 ? "file" : "files"} not committed here will not be in it.` : ""}`,
      buttons: [
        { label: "Stay here", value: "keep" },
        { label: "Start it", value: "go", style: "primary" },
      ],
      cancel: "keep",
    }).then((v) => v === "go"),
};
