// Projects and saved conversations: desktop/internal/api/projects.go and
// firstrun.go, field for field.

export interface Project {
  folder: string;
  name: string;
  pinned: boolean;
  /** Unix ms; 0: never. */
  lastOpened: number;
  missing: boolean;
  trusted: boolean;
  branch?: string;
  /** Its newest conversations, at most 5. */
  recent: Conversation[];
  /** Ids of its sessions running now. */
  live: string[];
}

export interface Conversation {
  path: string;
  id: string;
  title: string;
  named: boolean;
  started: number;
  updated: number;
  turns: number;
  /** The files it changed: its edit and write calls', or the most one turn changed as its snapshots saw, whichever is more. */
  files?: number;
  fork: boolean;
  /** The session it is open in. */
  session?: string;
  /** The matching line, for a search. */
  match?: string;
}

export interface ImportOffer {
  /** Something to copy, and the offer was not declined. */
  available: boolean;
  /** Declined before (Settings › General still offers it: the lists are filled either way). */
  declined: boolean;
  from: string;
  servers: ImportServer[];
  instructions: boolean;
  skills: number;
  commands: number;
  agents: number;
  guides: number;
  mcpServers: number;
  plugins: number;
  memory: number;
  /** Kyro Desktop uses Kyro Code's memory itself (sharing on, Kyro Code's home here): memory is never copied. */
  memory_shared?: boolean;
  /** Kyro Code's imports Kyro Desktop shares with it (loaded from Kyro Code's folder): never copied; plugins counts the
   * others. */
  plugins_shared?: number;
  exaKey: boolean;
  settings: boolean;
}

export interface ImportServer {
  name: string;
  kind: string;
  preset: string;
  url: string;
  hasKey: boolean;
  /** Kyro Code is signed in to it. The sign-in is not copied (the console
   * renews it at each use, so a shared copy would sign Kyro Code out): sign
   * in again in Kyro Desktop. */
  signedIn: boolean;
  account?: string;
  exists: boolean;
}

export interface ImportChoice {
  servers: string[];
  instructions: boolean;
  skills: boolean;
  commands: boolean;
  agents: boolean;
  guides: boolean;
  mcpServers: boolean;
  plugins: boolean;
  memory: boolean;
  exaKey: boolean;
  settings: boolean;
}

export interface ImportResult {
  copied: string[];
  problems: string[];
}

/** One exchange of a saved conversation (conversationTurns). */
export interface ConversationTurn {
  /** Its place among the user's messages (0 the first; -1 where earlier turns were compacted), as /rewind lists them. */
  index: number;
  /** What the user wrote (at most 4,000 bytes). */
  user: string;
  /** When the user sent it (unix ms), as the conversation's log says. */
  at?: number;
  /** Kyro's answers, without its thinking (at most 6, each at most 1,200 bytes). */
  replies: string[];
  tools: number;
  /** The turns before it were compacted into a summary. */
  summary?: boolean;
  /** The files its calls made (Kyro Cloud's pictures and songs), listed with Open and Show in folder; those of calls no longer in the messages are the first turn's. */
  media?: TurnMedia[];
}

/** A file a turn's call made: a picture or a song, by its path. */
export interface TurnMedia {
  kind: "picture" | "song";
  path: string;
  name: string;
  title?: string;
  seconds?: number;
}
