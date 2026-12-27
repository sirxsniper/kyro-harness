// What the shell's buttons and keys do, in one place, so the title bar,
// the rail, the header, the status bar and the keys agree.

import { getApp } from "./app.svelte";

/** Opens the command palette ("commands" starts it at "/"). The composer's
 * palette listens to "kd:palette"; getApp().ui.palette says it too. */
export function openPalette(mode: "palette" | "commands" = "palette"): void {
  const app = getApp();
  app.ui.palette = mode;
  window.dispatchEvent(new CustomEvent("kd:palette", { detail: { mode, text: mode === "commands" ? "/" : "" } }));
}

/** Opens one of the composer's popovers (Options, Attach, Context, history). */
export function openPopover(name: "options" | "attach" | "context" | "history" | "model"): void {
  const app = getApp();
  app.ui.popover = name;
  window.dispatchEvent(new CustomEvent("kd:popover", { detail: { name } }));
}

export function toggleSidebar(): void {
  const app = getApp();
  app.setPrefs({ sidebar: !app.prefs.sidebar });
}

/** The right panel: a column on wide windows, a drawer below 1280 px. */
export function toggleRight(tab?: "work" | "changes" | "pictures" | "session"): void {
  const app = getApp();
  if (app.width < 1280) {
    if (tab && tab !== app.ui.rightTab) {
      app.ui.rightTab = tab;
      app.ui.drawer = true;
    } else app.ui.drawer = !app.ui.drawer;
    return;
  }
  if (tab && tab !== app.ui.rightTab) {
    app.ui.rightTab = tab;
    if (tab !== "session") app.setPrefs({ rightTab: tab, rightPanel: true });
    else if (!app.prefs.rightPanel) app.setPrefs({ rightPanel: true });
    return;
  }
  app.setPrefs({ rightPanel: !app.prefs.rightPanel });
}

/** Undo / redo the last turn's files (/undo, /redo). */
export function undo(): void {
  void getApp().run("undo");
}

export function redo(): void {
  void getApp().run("redo");
}
