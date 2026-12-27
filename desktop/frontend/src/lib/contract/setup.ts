// The engine's setup outside a session: desktop/internal/api/setup.go,
// field for field. What kyro plugin, kyro mcp and kyro doctor do, the
// reserved ports, the engine's own files. What a session has loaded is its
// desktop.extensions command (protocol.ts).

export type PluginAction = "add" | "update" | "remove" | "enable" | "disable";

export interface PluginRequest {
  action: PluginAction;
  /** add: a git address or a folder. */
  source?: string;
  /** The plugin (update: "" for every one). */
  name?: string;
  /** The project the request is made from (its trust; the list `project` means). */
  folder?: string;
  /** The project's .kyro/plugins, not yours. */
  project?: boolean;
  /** The user said yes to the question a first call returned (ask), or agreed before. */
  yes?: boolean;
}

export type MCPAction = "add" | "remove" | "doctor";

export interface MCPRequest {
  action: MCPAction;
  /** The server (doctor: "" for every one that is on). */
  name?: string;
  folder?: string;
  project?: boolean;
  /** add: a program to run (command, args, env)… */
  command?: string;
  args?: string[];
  env?: Record<string, string>;
  /** …or an address to reach (url, headers, clientId when it gives none to sign in with). */
  url?: string;
  headers?: Record<string, string>;
  clientId?: string;
  /** Answer the question a first call returned: yes, and the index of the option chosen. */
  yes?: boolean;
  answer?: number;
}

export interface SetupLine {
  /** ok, warn, error, info, dim, title; text: a block it printed (show it monospaced). */
  level: "ok" | "warn" | "error" | "info" | "dim" | "title" | "text" | string;
  text: string;
}

/** The terminal's question: show the lines and detail, then send the same
 * request with yes (and answer). The last option is always "no". */
export interface SetupAsk {
  title: string;
  detail: string;
  options: string[];
}

export interface SetupResult {
  /** Done; not done: ask waits for the user's answer. */
  done: boolean;
  lines: SetupLine[];
  ask?: SetupAsk;
  /** The MCP servers tried (doctor). */
  servers?: MCPCheck[];
  /** Saved: an open session loads it with /reload (run_command reload), else at its next start. */
  reload?: boolean;
}

export interface MCPCheck {
  name: string;
  /** yours, project, plugin <name> */
  from: string;
  transport: string;
  /** Its command line or address, keys masked. */
  target: string;
  state: "connected" | "off" | "failed";
  tookMs?: number;
  tools: string[];
  why?: string;
  /** The last lines it wrote. */
  log?: string;
  /** Variables its settings name that are not set. */
  unset?: string[];
}

/** "Check this setup": kyro doctor's findings, without the terminal's. */
export interface DoctorReport {
  lines: DoctorLine[];
}

export interface DoctorLine {
  /** The app's name (engine, home, shell), Servers, This folder, Tools. */
  group: string;
  label: string;
  detail?: string;
  level: "ok" | "warn" | "info";
}

export type EngineFile = "instructions" | "project_instructions" | "settings" | "project_settings" | "memory" | "home";

export interface EngineFileRequest {
  which: EngineFile;
  /** The project, for the project's files. */
  folder?: string;
}
