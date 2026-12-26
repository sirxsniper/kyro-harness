// What the composer and the palette need of the window, in one place: the
// shell's App (getApp()): the backend, the prefs, the views (settings,
// changes, sessions, work, help, find, keys), the palette's and the
// popovers' open state, the session on screen, quitting, copying.

import type { Backend, Prefs, PrefsPatch } from "../../lib/contract";
import type { Session } from "../../lib/session/store.svelte";
import { getApp, type App } from "../shell/app.svelte";

export type View = "settings" | "changes" | "sessions" | "work" | "help" | "find" | "keys" | "pictures";

const app = (): App => getApp();

export const host = {
  get backend(): Backend {
    return app().backend;
  },

  get prefs(): Prefs | undefined {
    return app()?.prefs;
  },

  setPrefs(p: PrefsPatch): void {
    app().setPrefs(p);
  },

  /** The command palette: "" closed, "palette" (Ctrl K), "commands" (Ctrl Shift P: it starts at "/"). */
  get palette(): "" | "palette" | "commands" {
    return app()?.ui.palette ?? "";
  },
  set palette(v: "" | "palette" | "commands") {
    app().ui.palette = v;
  },

  /** The composer's popover the window asked for (the status bar's ring, a key). */
  get popover(): string {
    return app()?.ui.popover ?? "";
  },
  set popover(v: App["ui"]["popover"]) {
    app().ui.popover = v;
  },

  /** A card docks in the composer's place (the prompts area says it). */
  get docked(): boolean {
    return app()?.ui.docked ?? false;
  },

  /** The session on screen (the palette's). */
  get session(): Session | undefined {
    return app()?.active;
  },

  /** The right panel shows (the work strip is drawn only when it does not). */
  get rightPanel(): boolean {
    const a = app();
    if (!a) return true;
    return a.width >= 1280 ? a.prefs.rightPanel : a.ui.drawer;
  },

  /** Opens one of the window's views. */
  open(view: View, arg?: string): void {
    // /diff session: the changes view on that scope
    const scope = view === "changes" && (arg === "turn" || arg === "earlier" || arg === "session" || arg === "uncommitted") ? arg : undefined;
    app().openView(view, scope ? { scope, arg } : { arg });
  },

  /** Shows a saved conversation (or the session it is open in). */
  openConversation(folder: string, conversation: string, session?: string): void {
    void app().openConversation(folder, conversation, session);
  },

  /** Ctrl T: the last thinking, in full and live. */
  toggleThinking(): void {
    const a = app();
    a.thinkingOpen = !a.thinkingOpen;
  },

  quit(): Promise<void> {
    return app().quit();
  },

  copy(text: string): Promise<void> {
    return app().copy(text);
  },
};
