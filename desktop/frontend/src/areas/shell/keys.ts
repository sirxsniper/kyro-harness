// The window's keys the shell answers (design spec, DefaultKeys and
// prefs.keys): sessions, views, panels, find, help, quit, thinking, undo.
// The composer answers its own (send, stop, mode, palette, options …);
// a key another part handled (defaultPrevented) is left alone.

import { getApp } from "./app.svelte";
import { toggleRight, toggleSidebar, undo, redo } from "./actions";

export function keyName(e: KeyboardEvent): string {
  const parts: string[] = [];
  if (e.ctrlKey || e.metaKey) parts.push("Ctrl");
  if (e.altKey) parts.push("Alt");
  if (e.shiftKey) parts.push("Shift");
  let k = e.key;
  if (k === " ") k = "Space";
  else if (k.length === 1) k = k.toUpperCase();
  if (k !== "Control" && k !== "Shift" && k !== "Alt" && k !== "Meta") parts.push(k);
  return parts.join("+");
}

function norm(keys: string): string {
  return keys
    .split("+")
    .map((p) => (p.length === 1 ? p.toUpperCase() : p))
    .join("+");
}

function editable(t: EventTarget | null): boolean {
  const el = t as HTMLElement | null;
  return !!el && (el.isContentEditable || el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT");
}

/** Installs the handler; returns its removal. */
export function installKeys(): () => void {
  const app = getApp();
  const actions: Record<string, (e: KeyboardEvent) => boolean | void> = {
    newSession: () => void app.newSession(),
    newWindow: () => void app.backend.window("new"),
    openFolder: () => void app.openFolder(),
    settings: () => app.openView("settings"),
    workView: () => app.openView("work"),
    changes: () => app.openView("changes"),
    sessions: () => app.openView("sessions"),
    search: () => {
      app.ui.view = "conversation";
      app.ui.find = true;
    },
    sidebar: () => toggleSidebar(),
    rightPanel: () => toggleRight(),
    rightTab1: () => toggleRight("work"),
    rightTab2: () => toggleRight("changes"),
    rightTab3: () => toggleRight("pictures"),
    rightTab4: () => toggleRight("session"),
    rename: (e) => {
      // from the message box too (where the keys are after a send): F2 is nothing to it
      const box = (e.target as HTMLElement | null)?.dataset?.messageBox !== undefined;
      if ((editable(e.target) && !box) || !app.active) return false;
      app.ui.rename = app.active.id;
    },
    help: () => app.openView("help"),
    quit: () => void app.quit(),
    // a block: the arrow's value is "not mine" when false (the toggle's
    // false let the composer toggle it back)
    thinking: () => {
      app.thinkingOpen = !app.thinkingOpen;
    },
    copyLastReply: (e) => {
      if (editable(e.target) && window.getSelection()?.toString()) return false;
      void app.copyFrom("");
    },
    undo: (e) => {
      if (editable(e.target) || !app.active) return false;
      undo();
    },
    redo: (e) => {
      if (editable(e.target) || !app.active) return false;
      redo();
    },
  };

  const onKey = (e: KeyboardEvent) => {
    if (e.defaultPrevented || e.isComposing) return;
    const name = keyName(e);
    if (name === "Escape") {
      // the picture viewer closes on its own Esc (its dialog's), and nothing
      // else does; so does any open <dialog> (a box in Settings, the
      // sessions view's rewind, a lightbox): one Esc closes that box only,
      // never the view under it too
      if (app.ui.output || app.ui.picture || app.dialogs.length || app.ui.palette || document.querySelector(":popover-open, dialog[open]")) return;
      if (app.ui.help) {
        app.ui.help = false;
        e.preventDefault();
        return;
      }
      if (app.ui.drawer && app.width < 1280) {
        app.ui.drawer = false;
        e.preventDefault();
        return;
      }
      // Settings' own Esc decides (SettingsWindow's key): one Esc never
      // throws away a form typed in there
      if (app.ui.view === "settings") return;
      if (app.ui.view !== "conversation") {
        app.back();
        e.preventDefault();
      }
      return;
    }
    for (const [action, run] of Object.entries(actions)) {
      const want = app.keys(action);
      if (!want || want.includes(" ") || norm(want) !== name) continue;
      if (run(e) === false) return;
      e.preventDefault();
      return;
    }
  };
  window.addEventListener("keydown", onKey);
  return () => window.removeEventListener("keydown", onKey);
}
