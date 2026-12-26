// What you are writing in a session's message box: the text, the tray
// (files, pictures, pastes), the box's mode (a message, a shell command, a
// goal, a side question) and its history walk. Kept per session while the
// window runs, so switching sessions keeps each one's draft; the palette
// writes into it too ("/name " from the palette).

import type { AttachFile } from "../../lib/contract";

export type BoxMode = "message" | "shell" | "goal" | "side";

/** One thing in the tray. mention: a project file chosen in the @ list or
 * the Attach search (sent as @path#range in the text, as the terminal
 * does); file / picture: prepared by attach() or attachData() (sent as
 * attachments); paste: a long paste (sent as pastes). */
export type TrayItem =
  | { id: number; kind: "mention"; path: string; name: string; range?: string; detail?: string }
  | { id: number; kind: "file" | "picture"; file: AttachFile; url?: string }
  | { id: number; kind: "paste"; file: AttachFile; label: string; lines: number; size: number };

type WithoutId<T> = T extends unknown ? Omit<T, "id"> : never;

export class Draft {
  text = $state("");
  tray = $state<TrayItem[]>([]);
  mode = $state<BoxMode>("message");
  /** !!: the command and its output are kept from Kyro. */
  keep = $state(false);
  /** Options › Plan first: the next message plans first (/plan). */
  planFirst = $state(false);
  /** The box's own line (a refusal, "Wait for Kyro to finish first."). */
  note = $state<{ text: string; level: "info" | "warn" | "error" } | undefined>();
  /** Set while a send is on its way (the box keeps its text until the core has it). */
  sending = $state(false);
  /** Messages sent here (newest first), read once for ↑ and Ctrl R. */
  history: string[] | undefined;
  /** Where ↑ / ↓ are in history (-1: the draft itself) and the draft set aside. */
  walk = -1;
  stash = "";
  private seq = 0;
  /** "Pasted text 2": the pastes made in this session. */
  pastes = 0;
  /** The last message Kyro handed back to the box that the box took (input.back's n). */
  backSeen: number | undefined;

  nextId(): number {
    this.seq += 1;
    return this.seq;
  }

  add(item: WithoutId<TrayItem>): void {
    const it = { ...item, id: this.nextId() } as TrayItem;
    if (it.kind === "mention" && this.tray.some((x) => x.kind === "mention" && x.path === it.path && x.range === it.range)) return;
    this.tray.push(it);
  }

  remove(id: number): void {
    this.tray = this.tray.filter((x) => x.id !== id);
  }

  clear(): void {
    this.text = "";
    this.tray = [];
    this.note = undefined;
    this.walk = -1;
    this.stash = "";
    if (this.mode === "goal" || this.mode === "side") this.mode = "message";
  }

  get empty(): boolean {
    return this.text.trim() === "" && this.tray.length === 0;
  }
}

const drafts = new Map<string, Draft>();

/** The draft of a session (made on first use). */
export function draftOf(session: string): Draft {
  let d = drafts.get(session);
  if (!d) {
    d = new Draft();
    drafts.set(session, d);
  }
  return d;
}

/** A request for the message box to take the focus (the palette asks after
 * writing into a draft); the composer watches it. */
export const focusBox = $state({ n: 0 });
