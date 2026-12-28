// The backend the frontend calls: desktop/internal/api/api.go's Backend,
// method for method (the Go names with a lower-case first letter). Two
// implementations: the real one (backend/wails.ts, the Go service through
// Wails) and the mock (backend/mock), with scripted data, for work and
// tests in a plain browser. TestContractMatchesTypeScript (Go) checks that
// the method lists match.

import type {
  BootInfo,
  OpenPathRequest,
  PickRequest,
  Prefs,
  PrefsPatch,
  QuitResult,
  SaveBlobRequest,
  UpdateInfo,
  UserTheme,
  WindowAction,
  WindowInfo,
} from "./app";
import type { Conversation, ConversationTurn, ImportChoice, ImportOffer, ImportResult, Project } from "./projects";
import type { AlertEvent, AttachFile, CloseResult, Completion, FrameEvent, OpenEvent, OpenSessionRequest, SessionEvent, SessionInfo } from "./sessions";
import type { SessionCommand } from "./protocol";
import type { DoctorReport, EngineFileRequest, MCPRequest, MemoryRequest, MemoryResult, PluginRequest, SetupResult, SkillList, SkillListRequest, SkillRequest } from "./setup";

export interface Backend {
  // ---- app and window
  boot(): Promise<BootInfo>;
  setPrefs(p: PrefsPatch): Promise<Prefs>;
  window(action: WindowAction): Promise<WindowInfo>;
  quit(force: boolean): Promise<QuitResult>;
  openExternal(url: string): Promise<void>;
  openPath(req: OpenPathRequest): Promise<void>;
  pickFolder(req: PickRequest): Promise<string>;
  pickFiles(req: PickRequest): Promise<string[]>;
  pickSave(req: PickRequest): Promise<string>;
  /** Save a copy…: asks where (the system's dialog) and copies the file from the blob cache by its SHA-256; "" when cancelled. */
  saveBlob(req: SaveBlobRequest): Promise<string>;
  clipboardWrite(text: string): Promise<void>;
  /** Opens text in the user's editor; resolves with it as saved when the editor closes. */
  editText(text: string): Promise<string>;
  update(check: boolean): Promise<UpdateInfo>;
  installUpdate(): Promise<void>;
  /** Installs another release ("0.1.2"; "": the one before this), as installUpdate does. */
  installVersion(version: string): Promise<void>;

  // ---- first run and import
  importOffer(): Promise<ImportOffer>;
  import(choice: ImportChoice): Promise<ImportResult>;
  declineImport(): Promise<void>;

  // ---- projects and saved conversations
  projects(): Promise<Project[]>;
  addProject(folder: string): Promise<Project>;
  forgetProject(folder: string): Promise<void>;
  pinProject(folder: string, pinned: boolean): Promise<void>;
  conversations(folder: string): Promise<Conversation[]>;
  renameConversation(path: string, title: string): Promise<void>;
  deleteConversation(path: string): Promise<void>;
  searchConversations(folder: string, query: string): Promise<Conversation[]>;
  /** A saved conversation's exchanges, oldest first (at most the last 400): the sessions view's timeline. */
  conversationTurns(path: string): Promise<ConversationTurn[]>;

  // ---- live sessions
  openSession(req: OpenSessionRequest): Promise<SessionInfo>;
  sessions(): Promise<SessionInfo[]>;
  closeSession(id: string, force: boolean): Promise<CloseResult>;
  /** The result comes as the session's command_ack event with cmd.id. */
  command(id: string, cmd: SessionCommand, files?: Record<string, string>): Promise<void>;
  complete(id: string, what: "file" | "history", query: string): Promise<Completion[]>;
  focus(id: string, focused: boolean): Promise<void>;
  attach(paths: string[]): Promise<AttachFile[]>;
  attachData(name: string, mime: string, base64: string): Promise<AttachFile>;
  /** The system's own snipping (Windows); an AttachFile with an empty path when none was chosen in time. */
  captureScreen(): Promise<AttachFile>;
  /** The picture on the clipboard now, attached (the attach menu's "Paste from the clipboard"); an empty path when none. */
  clipboardPicture(): Promise<AttachFile>;

  // ---- the engine's setup outside a session (setup.ts)
  /** kyro plugin: add, update, remove, enable, disable. A question comes back as ask. */
  plugin(req: PluginRequest): Promise<SetupResult>;
  /** kyro mcp: add, remove, doctor. */
  mcpServer(req: MCPRequest): Promise<SetupResult>;
  /** "Check this setup" (kyro doctor). */
  doctor(folder: string): Promise<DoctorReport>;
  reservedPorts(): Promise<string[]>;
  setReservedPorts(ports: string[]): Promise<string[]>;
  /** Opens one of the engine's files in the editor (made when missing); resolves with its path. */
  openEngineFile(req: EngineFileRequest): Promise<string>;
  /** kyro skill: add (from a link, a folder, another app), update, remove, rollback, on, off, programs, link, unlink.
   * A question comes back as ask (with its id: sent back in asked or picksFor with the answer, CONTRACT.md 4b). */
  skill(req: SkillRequest): Promise<SetupResult>;
  /** Every skill for a folder, where each is from and whether it is on; other apps' skills on this computer. */
  skillList(req: SkillListRequest): Promise<SkillList>;
  /** Memory's notes, machines and switches: list, search, add, change, move, undo, delete, hosts, host_forget, get/set_settings. */
  memory(req: MemoryRequest): Promise<MemoryResult>;
  /** Themes of the user's own, then the plugins' (Settings › Appearance › Your own…). */
  themes(): Promise<UserTheme[]>;
  /** Reads a theme file (Kyro Desktop's or Kyro Code's) and keeps a copy among the user's own. */
  importTheme(path: string): Promise<UserTheme>;
  /** Writes a theme of the user's own (a plugin's is saved as a copy). */
  saveTheme(t: UserTheme): Promise<UserTheme>;

  // ---- events (returns a function that stops listening)
  on<E extends keyof BackendEvents>(event: E, f: (payload: BackendEvents[E]) => void): () => void;
}

export interface BackendEvents {
  "kd:frame": FrameEvent;
  "kd:session": SessionEvent;
  "kd:alert": AlertEvent;
  "kd:projects": null;
  "kd:prefs": Prefs;
  "kd:window": WindowInfo;
  "kd:update": UpdateInfo;
  "kd:open": OpenEvent;
}

/** The Go method each Backend method calls (ui.Desktop's). */
export const goMethods: Record<Exclude<keyof Backend, "on">, string> = {
  boot: "Boot",
  setPrefs: "SetPrefs",
  window: "Window",
  quit: "Quit",
  openExternal: "OpenExternal",
  openPath: "OpenPath",
  pickFolder: "PickFolder",
  pickFiles: "PickFiles",
  pickSave: "PickSave",
  saveBlob: "SaveBlob",
  clipboardWrite: "ClipboardWrite",
  editText: "EditText",
  update: "Update",
  installUpdate: "InstallUpdate",
  installVersion: "InstallVersion",
  importOffer: "ImportOffer",
  import: "Import",
  declineImport: "DeclineImport",
  projects: "Projects",
  addProject: "AddProject",
  forgetProject: "ForgetProject",
  pinProject: "PinProject",
  conversations: "Conversations",
  renameConversation: "RenameConversation",
  deleteConversation: "DeleteConversation",
  searchConversations: "SearchConversations",
  conversationTurns: "ConversationTurns",
  openSession: "OpenSession",
  sessions: "Sessions",
  closeSession: "CloseSession",
  command: "Command",
  complete: "Complete",
  focus: "Focus",
  attach: "Attach",
  attachData: "AttachData",
  captureScreen: "CaptureScreen",
  clipboardPicture: "ClipboardPicture",
  plugin: "Plugin",
  mcpServer: "MCPServer",
  doctor: "Doctor",
  reservedPorts: "ReservedPorts",
  setReservedPorts: "SetReservedPorts",
  openEngineFile: "OpenEngineFile",
  skill: "Skill",
  skillList: "SkillList",
  memory: "Memory",
  themes: "Themes",
  importTheme: "ImportTheme",
  saveTheme: "SaveTheme",
};

/** The bound Go service's full name prefix. */
export const goService = "github.com/sirxsniper/kyro-harness/desktop/internal/ui.Desktop.";
