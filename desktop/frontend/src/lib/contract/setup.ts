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
  /** A pick list (a collection's skills): tick items (on: ticked at first), then send the same request with yes,
   * picks (the indexes ticked) and picksFor (this id); options are the dialog's two buttons (Install, No). */
  multi?: boolean;
  items?: SetupAskItem[];
  /** skill's questions: what this question shows and what its yes would do. An answer counts only when it is sent
   * back with it (SkillRequest.asked, or picksFor for a pick list); a question whose source changed is asked again. */
  id?: string;
}

/** One row of a pick list. */
export interface SetupAskItem {
  label: string;
  detail: string;
  on: boolean;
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

// ---- skills (kyro skill), memory (kyro memory): no session needed

export type SkillAction = "add" | "update" | "remove" | "rollback" | "on" | "off" | "programs_on" | "programs_off" | "link" | "unlink";

/** One kyro skill command (skillList is its list). */
export interface SkillRequest {
  action: SkillAction;
  /** add: a link, a folder or harness:name ("claude:pdf"); link, unlink: a folder or an app (claude, pi, dsh, agents, codex). */
  source?: string;
  /** The skill or bundle (on, off, remove, rollback, programs_*; update: "" for every import); add: the bundle's name. */
  name?: string;
  /** add: a collection's skills chosen before, by name. */
  pick?: string[];
  /** A branch, tag or commit (add, update). */
  ref?: string;
  /** The project (its trust, its skills, the list project means); the backend names its own home when none. */
  folder?: string;
  /** This project's .kyro/plugins, not yours. */
  project?: boolean;
  /** on, off: the bundle of that name. */
  bundle?: boolean;
  /** update, rollback, remove, programs_*: the bundle's copy, as its row's scope says (user: Kyro Desktop's own; shared:
   * Kyro Code's, shared with it; project). */
  scope?: "" | "user" | "shared" | "project";
  /** The answers to the questions the calls before returned (CONTRACT.md 4b): answers in the order the questions came,
   * asked the ask.id of each, picks the rows ticked in the pick list (left out: none yet) and picksFor its ask.id. */
  yes?: boolean;
  answer?: number;
  answers?: number[];
  asked?: string[];
  picks?: number[] | null;
  picksFor?: string;
}

export interface SkillListRequest {
  folder?: string;
}

/** Every skill for a folder, as a session there loads them (SkillList in api/setup.go). */
export interface SkillList {
  skills: SkillRow[];
  bundles: SkillBundle[];
  found: SkillHarness[];
  folders: SkillFolder[];
  /** How many bytes of the prompt the list of skills takes, of promptBudget. */
  promptBytes: number;
  promptBudget: number;
  /** How many of Kyro Code's skills added from links are left out while Kyro Desktop does not share with Kyro Code. */
  unshared?: number;
}

export interface SkillRow {
  name: string;
  description: string;
  /** built-in, user, project, plugin <bundle>, other (<folder>) */
  source: string;
  bundle: string;
  /** The app it was written for: kyro, claude, anthropic, pi, dsh, agents (plain Agent Skills), other. */
  origin: string;
  /** The link it was installed from (imports). */
  from: string;
  /** user-only: on, started by the user only (/skill:name). */
  state: "on" | "off" | "user-only" | string;
  afterReload?: "on" | "off" | string;
  hidden: boolean;
  /** Shared with Kyro Code, which has it off (its own choice; read only). */
  offInCode?: boolean;
  dir: string;
}

export interface SkillBundle {
  name: string;
  /** user, project, shared (Kyro Code's imports) */
  scope: "user" | "project" | "shared" | string;
  from: string;
  commit: string;
  /** "" for a Kyro plugin; an import's format (skill, skill-collection, flat-skills, claude-plugin, claude-marketplace,
   * pi-package, dsh-bundle, kyro-plugin). */
  format: string;
  harness: string;
  state: "on" | "off" | "problem" | "replaced" | string;
  /** replaced: whose copy is used instead ("the project's", "Kyro Desktop's own"). */
  replacedBy?: string;
  programsOn: boolean;
  runsPrograms: boolean;
  skills: string[];
  problem?: string;
}

/** Another app's skills on this computer. */
export interface SkillHarness {
  /** claude, pi, dsh, agents, codex, kyro, desktop */
  id: string;
  title: string;
  folders: string[];
  count: number;
  skills: string[];
  /** The skills' lines, in skills' order. */
  descriptions: string[];
  note?: string;
}

export interface SkillFolder {
  dir: string;
  /** The skills in it; hidden: those of them a skill of the same name hides (yours, an import's). */
  count: number;
  hidden?: number;
}

export type MemoryAction = "list" | "search" | "add" | "change" | "move" | "undo" | "delete" | "hosts" | "host_forget" | "get_settings" | "set_settings" | "stamp";
export type MemoryKind = "user" | "host" | "project" | "decision" | "command" | "reference" | "note";
export const memoryKinds: MemoryKind[] = ["user", "host", "project", "decision", "command", "reference", "note"];

/** One request of the Memory section; a field left out is not changed. */
export interface MemoryRequest {
  action: MemoryAction;
  /** The project "this project" means; the backend names its own home when none. */
  folder?: string;
  /** list, search, stamp: "" (yours and this project's), user, project, all (every project's); add, move: user or project. */
  scope?: "" | "user" | "project" | "all";
  query?: string;
  /** A note's id as the list gives it (u-…, p-…), or a machine's key (host_forget; hosts: that machine with every visit). */
  id?: string;
  text?: string;
  subject?: string;
  /** add, change: the note's kind; list, search: only the notes of this kind. */
  kind?: MemoryKind | string;
  hosts?: string[];
  /** list: at most this many notes and machines (left out: all); moreNotes and moreHosts say how many more there are. */
  limit?: number;
  hostLimit?: number;
  /** set_settings: {on, auto, shared}, each left out stays. */
  value?: { on?: boolean; auto?: boolean; shared?: boolean };
}

export interface MemoryResult {
  notes: MemoryNote[];
  hosts: MemoryHost[];
  settings: MemorySettings;
  counts: MemoryCounts;
  /** What the request did ("Memory saved: …"). */
  line?: string;
  /** How many notes and machines matched but were left out (limit, hostLimit). */
  moreNotes?: number;
  moreHosts?: number;
  /** Changes when what a list shows may have: the window's focus asks for it alone (stamp) and reads again only then. */
  stamp?: string;
}

export interface MemoryNote {
  id: string;
  scope: "user" | "project" | string;
  project: string;
  /** The project's folder (another project's notes). */
  folder?: string;
  kind: MemoryKind | string;
  subject: string;
  hosts: string[];
  tags: string[];
  text: string;
  /** user, model, auto */
  source: string;
  /** Unix ms; updated 0: never changed. */
  saved: number;
  updated: number;
  /** The text an update replaced (undo brings it back). */
  previous?: string;
  /** Another project's: changed from that project. */
  readOnly?: boolean;
}

export interface MemoryHost {
  key: string;
  label: string;
  address: string;
  ct: string;
  via: string;
  users: string[];
  aliases: string[];
  projects: string[];
  first: number;
  last: number;
  /** Newest first: a list's newest few, every visit for hosts with its id. */
  activity: MemoryActivity[];
  /** How many visits are recorded. */
  activities: number;
}

export interface MemoryActivity {
  at: number;
  project: string;
  session: string;
  commands: string[];
  ok: boolean;
}

export interface MemorySettings {
  on: boolean;
  auto: boolean;
  /** Kyro Desktop uses Kyro Code's memory and imported skills. */
  shared: boolean;
  /** It can: the installed app, with Kyro Code's home on this computer. */
  sharedAvailable: boolean;
  /** The folder memory is kept in now. */
  where: string;
  /** What Kyro Code keeps that sharing brings (its notes, its skills added from links): said before sharing is turned off. */
  codeNotes?: number;
  codeImports?: number;
}

export interface MemoryCounts {
  yours: number;
  project: number;
  machines: number;
}
