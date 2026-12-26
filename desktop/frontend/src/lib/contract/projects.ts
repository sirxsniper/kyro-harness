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
  fork: boolean;
  /** The session it is open in. */
  session?: string;
  /** The matching line, for a search. */
  match?: string;
}

export interface ImportOffer {
  available: boolean;
  from: string;
  servers: ImportServer[];
  instructions: boolean;
  skills: number;
  commands: number;
  agents: number;
  mcpServers: number;
  plugins: number;
  memory: number;
  exaKey: boolean;
  settings: boolean;
}

export interface ImportServer {
  name: string;
  kind: string;
  preset: string;
  url: string;
  hasKey: boolean;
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
