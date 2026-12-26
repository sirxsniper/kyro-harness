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
  UpdateInfo,
  WindowAction,
  WindowInfo,
} from "./app";
import type { Conversation, ImportChoice, ImportOffer, ImportResult, Project } from "./projects";
import type { AlertEvent, AttachFile, CloseResult, Completion, FrameEvent, OpenEvent, OpenSessionRequest, SessionEvent, SessionInfo } from "./sessions";
import type { SessionCommand } from "./protocol";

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
  clipboardWrite(text: string): Promise<void>;
  /** Opens text in the user's editor; resolves with it as saved when the editor closes. */
  editText(text: string): Promise<string>;
  update(check: boolean): Promise<UpdateInfo>;
  installUpdate(): Promise<void>;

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
  clipboardWrite: "ClipboardWrite",
  editText: "EditText",
  update: "Update",
  installUpdate: "InstallUpdate",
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
  openSession: "OpenSession",
  sessions: "Sessions",
  closeSession: "CloseSession",
  command: "Command",
  complete: "Complete",
  focus: "Focus",
  attach: "Attach",
  attachData: "AttachData",
};

/** The bound Go service's full name prefix. */
export const goService = "github.com/sirxsniper/kyro-harness/desktop/internal/ui.Desktop.";
