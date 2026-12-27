// Live sessions: desktop/internal/api/sessions.go and api.go's events,
// field for field.

export interface OpenSessionRequest {
  folder: string;
  /** "new" (default), "continue" (the newest here), or a saved conversation's path or id. */
  conversation?: string;
  mode?: "ask" | "auto" | "bypass";
  /** "<server>/<model id>". */
  model?: string;
  effort?: string;
  /** "" none, "auto" a new worktree, or its name. */
  worktree?: string;
  /** user@host[:/path] */
  host?: string;
  sandbox?: boolean;
  /** A first message, sent once the session is ready. */
  message?: string;
}

export interface SessionInfo {
  /** The window's id: s1, s2… */
  id: string;
  folder: string;
  pid: number;
  conversation: string;
  /** The process's life; the session's own state is in its status part. */
  state: "starting" | "ready" | "ended";
  started: number;
  why?: string;
  code?: number;
  log?: string;
}

export interface CloseResult {
  closed: boolean;
  /** It works or waits for an answer: ask, then close with force. */
  working: boolean;
}

export interface FileRef {
  /** SHA-256, lower-case hex. */
  blob: string;
  name: string;
  size: number;
  content_type: string;
  kind: "picture" | "text" | "file";
}

export interface Completion {
  value: string;
  label?: string;
  detail?: string;
}

export interface AttachFile {
  path: string;
  name: string;
  size: number;
  mime: string;
  /** picture/text: attach `ref`; file: put `mention` in the text. */
  kind: "picture" | "text" | "file";
  ref: FileRef;
  mention?: string;
  /** /kd/blob/<sha> for a picture. */
  preview?: string;
}

// ---- events (Wails events, by name) ----

export const EvFrame = "kd:frame";
export const EvSession = "kd:session";
export const EvAlert = "kd:alert";
export const EvProjects = "kd:projects";
export const EvPrefs = "kd:prefs";
export const EvWindow = "kd:window";
export const EvUpdate = "kd:update";
export const EvOpen = "kd:open";

/** One frame of a session core, whole. */
export interface FrameEvent {
  session: string;
  frame: CoreFrame;
}

export interface SessionEvent {
  session: string;
  /** changed: its conversation changed (/new, /resume, /fork): info.conversation. */
  what: "started" | "ready" | "changed" | "ended";
  info: SessionInfo;
}

export interface AlertEvent {
  session: string;
  title: string;
  body: string;
}

export interface OpenEvent {
  session?: string;
  folder?: string;
  /** The session that asked for the folder (its /worktree made a worktree to
   * work in): open a session there. */
  from?: string;
}

/** A session core's frame (internal/desktop/wire.Out). */
export type CoreFrame =
  | { t: "hello"; proto: number; version: string; pid: number; root: string; home: string; blobs: string }
  | { t: "events"; events: ProtocolEvent[] }
  | { t: "alert"; title: string; body: string }
  | { t: "bye"; why?: string; code?: number }
  /** The session went on in another folder (/worktree new): the backend opens it (kd:open). */
  | { t: "open"; folder: string; args: string[] }
  /** The session opened a file in the user's editor (/instructions): the backend did it. */
  | { t: "edit"; path: string; line?: number };

import type { ProtocolEvent } from "./protocol";
