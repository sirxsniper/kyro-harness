// How the prompts area reaches the app: the backend, the sessions, showing a
// session, and the shell's own toasts, dialogs and docked flag. The shell's
// state (areas/shell/app.svelte.ts, getApp()) gives them when it exists;
// configurePrompts() sets them directly (the tests, the dev page); without
// either the area keeps its own toasts and dialogs and the backend is the
// app's (lib/backend).

import type { AppInfo, Backend, Level } from "../../lib/contract";
import { backend as appBackend } from "../../lib/backend";
import type { Session, Sessions } from "../../lib/session/store.svelte";

/** What the area uses of the shell's App (a structural subset of it). */
export interface ShellApp {
  backend: Backend;
  /** The app (its folder: where the sign-ins are kept), once booted. */
  info?: AppInfo;
  sessions: Sessions;
  /** Shows a session in the conversation view. */
  show(id: string): void;
  ui: { docked: boolean };
  toasts: { id: number; level: Level; title: string; body?: string; action?: { label: string; run: () => void }; session?: string }[];
  toast(t: { level: Level; title: string; body?: string; action?: { label: string; run: () => void }; session?: string }): number;
  dismiss(id: number): void;
  /** Holds an info or ok toast while the pointer or focus is on it. */
  holdToast?(id: number, held: boolean): void;
  dialogs: { id: number; title: string; body?: string; buttons: { id: string; label: string; variant?: string }[]; cancel?: string; answer: (button: string) => void }[];
  ask(d: { title: string; body?: string; buttons: { id: string; label: string; variant?: "primary" | "secondary" | "danger-solid" | "ghost" }[]; cancel?: string }): Promise<string>;
}

interface Config {
  backend?: Backend;
  sessions?: Sessions;
  showSession?: (id: string) => void;
}

// The shell's state, looked up by name so this area builds before it and
// without it (an eager glob of a file that is not there is empty).
const shellModule = import.meta.glob("../shell/app.svelte.ts", { eager: true }) as Record<string, { getApp?: () => ShellApp | undefined }>;

let config: Config = {};

/** Sets what the area uses instead of the shell's app state. */
export function configurePrompts(c: Config): void {
  config = { ...config, ...c };
}

/** The shell's app state, when there is one (and the area is not configured apart from it). */
export function shell(): ShellApp | undefined {
  if (config.backend || config.sessions) return undefined;
  for (const m of Object.values(shellModule)) {
    try {
      const a = m.getApp?.();
      if (a && a.sessions) return a;
    } catch {
      /* not made yet */
    }
  }
  return undefined;
}

/** The backend the area calls. */
export async function promptsBackend(): Promise<Backend> {
  return config.backend ?? shell()?.backend ?? appBackend;
}

/** The app's sessions, when known. */
export function promptsSessions(): Sessions | undefined {
  return config.sessions ?? shell()?.sessions;
}

export function findSession(id: string): Session | undefined {
  return promptsSessions()?.get(id);
}

/** Shows a session in the window: the shell's way, or the store's active one. */
export function showSession(id: string): void {
  if (config.showSession) return config.showSession(id);
  const app = shell();
  if (app) return app.show(id);
  const s = promptsSessions();
  if (s) s.activeId = id;
}

/** Shows what kd:open names (a notification clicked, a second launch with a
 * folder, the session a /worktree new started): the session, or a session
 * in the folder. The shell does this itself when it is there. */
export async function routeOpen(e: { session?: string; folder?: string; from?: string }): Promise<void> {
  if (e.session) {
    showSession(e.session);
    return;
  }
  if (!e.folder) return;
  const running = promptsSessions()?.list.find((s) => s.info.folder === e.folder && s.info.state !== "ended");
  if (running) {
    showSession(running.id);
    return;
  }
  const b = await promptsBackend();
  const info = await b.openSession({ folder: e.folder });
  showSession(info.id);
}
