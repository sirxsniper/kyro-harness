// The sessions as the window knows them: each session's transcript, state
// and open prompt, kept up to date from its core's frames (reactive with
// Svelte 5 runes). Every component reads them from here; it sends with
// send(), which resolves with the command's result.

import type { Backend, CommandAckEvent, CoreFrame, Item, SessionCommand, SessionInfo } from "../contract";
import { newCommandId } from "../contract";
import { tidy } from "../ui/memory";
import { apply, emptyTranscript, openPrompt, openPrompts, type Transcript } from "./reduce";

type Distribute<T> = T extends unknown ? Omit<T, "id"> : never;
export type CommandWithoutId = Distribute<SessionCommand>;

export class Session {
  readonly id: string;
  info = $state<SessionInfo>() as SessionInfo;
  t = $state<Transcript>(emptyTranscript());
  /** The core's hello (its folder, version, pid). */
  hello = $state<Extract<CoreFrame, { t: "hello" }> | undefined>();
  /** How it ended (bye). */
  bye = $state<Extract<CoreFrame, { t: "bye" }> | undefined>();
  readonly prompt = $derived(openPrompt(this.t) as Item | undefined);
  /** Every prompt waiting, the oldest first (the newest is prompt). */
  readonly prompts = $derived(openPrompts(this.t));
  readonly status = $derived(this.t.state.status);
  private waiters = new Map<string, (a: CommandAckEvent) => void>();
  private backend: Backend;

  constructor(backend: Backend, info: SessionInfo) {
    this.backend = backend;
    this.id = info.id;
    this.info = info;
  }

  /** Applies one frame of the core. */
  take(frame: CoreFrame): void {
    switch (frame.t) {
      case "hello":
        this.hello = frame;
        return;
      case "events": {
        const working = this.t.state.status?.state === "working";
        for (const ev of frame.events) {
          const ack = apply(this.t, ev);
          if (ack) {
            const w = this.waiters.get(ack.command_id);
            if (w) {
              this.waiters.delete(ack.command_id);
              w(ack);
            }
          }
        }
        // a turn's end: what its stream left behind goes back
        if (working && this.t.state.status?.state !== "working") tidy();
        return;
      }
      case "bye":
        this.bye = frame;
        return;
    }
  }

  /** Sends a command; resolves with its result (command_ack). */
  send(cmd: CommandWithoutId, files?: Record<string, string>): Promise<CommandAckEvent> {
    const id = newCommandId();
    const full = { ...cmd, id } as SessionCommand;
    return new Promise((resolve, reject) => {
      this.waiters.set(id, resolve);
      this.backend.command(this.id, full, files).catch((e) => {
        this.waiters.delete(id);
        reject(e);
      });
    });
  }
}

export class Sessions {
  list = $state<Session[]>([]);
  activeId = $state<string | undefined>();
  readonly active = $derived(this.list.find((s) => s.id === this.activeId));
  private backend: Backend;
  private stop: (() => void)[] = [];
  /** The sessions taken off the list (closed): what their cores still
   * send (their last frames, bye, their end) is no session again. */
  private closed = new Set<string>();

  constructor(backend: Backend) {
    this.backend = backend;
  }

  get(id: string): Session | undefined {
    return this.list.find((s) => s.id === id);
  }

  /** Takes a session off the list for good (it was closed): the next one
   * is shown in its place, and what its core sends after this is dropped
   * (a core stops in the background: its last frames and its end come
   * after the close returned). */
  forget(id: string): void {
    this.closed.add(id);
    const i = this.list.findIndex((s) => s.id === id);
    if (i >= 0) this.list.splice(i, 1);
    if (this.activeId === id) this.activeId = this.list[0]?.id;
  }

  /** Listens to the backend's session events; call once. */
  listen(): void {
    this.stop.push(
      this.backend.on("kd:session", (e) => {
        if (this.closed.has(e.session)) return;
        let s = this.get(e.session);
        if (!s) {
          // The end of a session this window does not have is no session
          // to show: its conversation is saved (the rail lists it).
          if (e.what === "ended") return;
          s = new Session(this.backend, e.info);
          this.list.push(s);
        } else {
          s.info = e.info;
        }
      }),
      this.backend.on("kd:frame", (e) => {
        if (this.closed.has(e.session)) return;
        let s = this.get(e.session);
        if (!s) {
          // A session's first frame makes it (a reloaded page, CONTRACT 9);
          // its bye alone does not.
          if (e.frame.t === "bye") return;
          s = new Session(this.backend, { id: e.session, folder: "", pid: 0, conversation: "", state: "ready", started: Date.now() });
          this.list.push(s);
        }
        s.take(e.frame);
      }),
    );
  }

  close(): void {
    this.stop.forEach((f) => f());
    this.stop = [];
  }
}
