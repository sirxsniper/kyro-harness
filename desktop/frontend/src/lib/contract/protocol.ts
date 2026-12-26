// The session protocol: what a session core sends in its events frames and
// what the session store keeps. These are the console's remote-control
// events, items and state parts exactly as the engine makes them
// (internal/tui/remote_items.go, remote_state.go, remote_prompts.go,
// remote_workflow.go, remote_models.go), plus the desktop's own (the
// "desktop" state part, the desktop.* commands). Fields not listed may
// appear: keep and ignore them. docs/desktop/CONTRACT.md explains each.

// ---------------------------------------------------------------- events

export type ProtocolEvent =
  | SnapshotEvent
  | ItemAddEvent
  | ItemUpdateEvent
  | ItemAppendEvent
  | ItemRemoveEvent
  | ItemTruncateEvent
  | CommandAckEvent
  | StateEvent;

/** The whole transcript and state: the session started, or /new, /resume,
 * /fork, a compaction or a rewind reset it, or the window fell behind. */
export interface SnapshotEvent {
  type: "snapshot";
  reason: "start" | "new" | "resume" | "fork" | "compacted" | "rewind" | "resync" | string;
  omitted: number;
  items: Item[];
  state?: Partial<StateParts>;
}

export interface ItemAddEvent {
  type: "item_add";
  id: string;
  kind: ItemKind;
  parent?: string;
  fields: Record<string, unknown>;
}

/** Some fields change; a null value removes that field. */
export interface ItemUpdateEvent {
  type: "item_update";
  id: string;
  fields: Record<string, unknown>;
}

/** Text added at the end of a text field (a streamed reply). */
export interface ItemAppendEvent {
  type: "item_append";
  id: string;
  field: string;
  text: string;
}

export interface ItemRemoveEvent {
  type: "item_remove";
  id: string;
}

/** This top-level item and every top-level item after it go (a rewind). */
export interface ItemTruncateEvent {
  type: "item_truncate";
  id: string;
}

export interface CommandAckEvent {
  type: "command_ack";
  command_id: string;
  status: "accepted" | "refused" | "prompt";
  /** done, ran, changed, answered, started, told, queued, stopping, taken_back, asked,
   * waiting_for_connection, no_model, completed, refused … */
  what?: string;
  message?: string;
  lines?: { level: Level; text: string }[];
  /** The prompt the command opened (status "prompt"). */
  prompt_id?: string;
  /** Text taken back (take_back, stop): put it back in the message box. */
  text?: string;
  files?: { blob: string; status: "attached" | "refused"; message?: string }[];
  completions?: { value: string; label?: string; detail?: string }[];
  /** A desktop.* command's result (DesktopResults). */
  result?: unknown;
}

/** State parts that changed, each whole. */
export interface StateEvent extends Partial<StateParts> {
  type: "state";
}

// ---------------------------------------------------------------- items

export type Level = "info" | "warn" | "error" | "ok" | "limit";

/** A file an item refers to: its bytes are at /kd/blob/<blob>. */
export interface BlobRef {
  blob: string;
  name?: string;
  alt?: string;
  /** The first 4 KB of a long text, shown until the whole is loaded. */
  preview?: string;
  lines?: number;
}

/** A text field: the text itself, or a file for a text longer than 256 KB. */
export type TextOrBlob = string | BlobRef;

export type ItemKind =
  | "welcome"
  | "history"
  | "user_message"
  | "assistant_message"
  | "reasoning"
  | "tool_call"
  | "notice"
  | "guide"
  | "command_output"
  | "document"
  | "turn_end"
  | "todo"
  | "workflow"
  | "workflow_phase"
  | "agent"
  | "job"
  | "goal"
  | "compacted"
  | PromptKind;

export type PromptKind = "permission" | "question" | "field" | "picker";

export const PromptKinds: PromptKind[] = ["permission", "question", "field", "picker"];

/** An item as the store keeps it: its fields typed by kind (ItemFields). */
export interface Item<K extends ItemKind = ItemKind> {
  id: string;
  kind: K;
  parent?: string;
  fields: K extends keyof ItemFields ? ItemFields[K] : Record<string, unknown>;
}

/** Every item may carry `turn`: the turn it was made in. */
interface Base {
  turn?: number;
}

export interface ItemFields {
  welcome: Base & { mode: Mode };
  history: Base & { turns: { user: string; replies: string[]; tools: number }[]; earlier: number };
  user_message: Base & {
    text: string;
    from: "terminal" | "remote";
    note?: string;
    shell?: boolean;
    private?: boolean;
    command_id?: string;
    attachments?: BlobRef[];
    pastes?: BlobRef[];
  };
  assistant_message: Base & { text?: string; done: boolean; refusal?: string };
  reasoning: Base & { text: string; done: boolean; took_ms?: number };
  tool_call: Base & ToolCallFields;
  notice: Base & {
    text: string;
    level: Level;
    /** queued, stopped, taken_back, carry_on, weekly_limit, hook, bypass, no_model, secrets, goal, background … */
    tag?: string;
    sub?: string;
    hint?: string;
    code?: string;
    action?: string;
    /** The work item a background notice is about (job3, run2). */
    item?: string;
    event?: string;
  };
  guide: Base & { label: string; guide: string; note: string; sub?: string };
  command_output: Base & { text: TextOrBlob };
  document: Base & { text: TextOrBlob; header?: string };
  turn_end: Base & TurnEndFields;
  todo: Base & { items: { text: string; status: "pending" | "in_progress" | "completed" | "cancelled"; started_at?: number }[] };
  workflow: Base & WorkflowFields;
  workflow_phase: Base & { text: string };
  agent: Base & AgentFields;
  job: Base & JobFields;
  goal: Base & { card: "met"; text: string; status: string; turns: number };
  compacted: Base & { title: string; figures: string; summary: TextOrBlob; request: string };
  permission: Base & PermissionFields;
  question: Base & QuestionFields;
  field: Base & FieldFields;
  picker: Base & PickerFields;
}

export type ToolStatus = "writing" | "running" | "done" | "attention" | "denied" | "stopped" | "error";
export type ToolFamily = "command" | "read" | "edit" | "write" | "search" | "web" | "agent" | "mcp" | "other";
/** Danger flags, every mode: delete, leave, stop, system, discard, secrets, disaster. */
export type DangerFlag = "delete" | "leave" | "stop" | "system" | "discard" | "secrets" | "disaster";

export interface ToolCallFields {
  name: string;
  label: string;
  icon: string;
  family: ToolFamily;
  status: ToolStatus;
  /** Characters of the call written so far (writing). */
  size?: number;
  summary?: string;
  model_summary?: string;
  input?: Record<string, unknown>;
  /** A check Kyro ran itself. */
  auto?: boolean;
  flags?: DangerFlag[];
  /** Ran in Bypass where Auto would have asked. */
  unasked?: boolean;
  sub?: string;
  started_at?: number;
  /** The last lines of output while it runs. */
  progress?: string[];
  display?: string;
  result?: TextOrBlob;
  result_format?: "markdown";
  diff?: TextOrBlob;
  /** "numbered": each line starts with its line number, then +, - or a space. */
  diff_format?: "numbered";
  added?: number;
  removed?: number;
  diff_more?: number;
  path?: string;
  /** A file or address its line links to (the picture a screenshot saved). */
  link?: string;
  images?: BlobRef[];
  duration_ms?: number;
  exit_code?: number;
  reason?: string;
}

export interface TurnEndFields {
  outcome: "done" | "stopped";
  checks: "checked" | "failing" | "unchecked" | "no_checks" | "none";
  tool_calls: number;
  duration_ms: number;
  evidence?: string[];
  changed?: { path: string; added: number; removed: number; binary: boolean }[];
  still_working?: string[];
  suggestion?: string;
  write_tps?: number;
  think_ms?: number;
  ttft_ms?: number;
  tokens_in?: number;
  tokens_out?: number;
  context_used?: number;
}

export interface WorkflowFields {
  state: "running" | "finished" | "failed" | "stopped";
  phases: {
    name: string;
    state: "done" | "running" | "stopped" | "failed" | "skipped" | "todo";
    started_at?: number;
    ended_at?: number;
    took_ms?: number;
    [k: string]: unknown;
  }[];
  [k: string]: unknown;
}

export interface AgentFields {
  role: string;
  title: string;
  task?: string;
  state: "running" | "finished" | "failed" | "stopped";
  view: "work";
  started_at: number;
  ended_at?: number;
  background?: boolean;
  phase?: string;
  activity?: string;
  tool_calls?: number;
  report?: TextOrBlob;
  files?: { path: string; added: number; removed: number }[];
  words?: string;
  stopped_by?: string;
}

export interface JobFields {
  view: "work";
  state: string;
  started_at: number;
  ended_at?: number;
  label: string;
  command: string;
  pid: number;
  log: string;
  tail?: string[];
  exit_code?: number;
  stopped_by?: string;
}

// ---------------------------------------------------------------- prompts

/** How a prompt was answered: it stays in the transcript, resolved. */
export interface Resolved {
  by: "terminal" | "remote" | "cancelled";
  command_id?: string;
  option_id?: string;
  action?: string;
  text?: string;
  label?: string;
  dismissed?: boolean;
}

export interface PromptOption {
  id: string;
  label: string;
  description?: string;
  style?: "primary" | "danger";
  /** Its answer carries text (permission "no": what to do instead). */
  with_text?: boolean;
  recommended?: boolean;
  group?: string;
  current?: boolean;
  disabled?: boolean;
}

export interface PermissionFields {
  title: string;
  tool: string;
  summary: string;
  category: string;
  input?: Record<string, unknown>;
  /** "Why it asks", with the risky part. */
  reason?: string;
  detail?: string;
  sub?: string;
  /** What "don't ask again" covers; absent: no "always" option. */
  remember?: string;
  preview?: {
    path: string;
    added: number;
    removed: number;
    new_file: boolean;
    diff_format: "numbered";
    diff?: TextOrBlob;
    error?: string;
  };
  /** once, always (when offered), no (with_text). */
  options: PromptOption[];
  resolved?: Resolved;
}

export interface QuestionFields {
  text: string;
  header?: string;
  allow_text: boolean;
  text_max: number;
  text_label: string;
  placeholder: string;
  options?: PromptOption[];
  /** The document item shown above it (a plan, the checks, a goal's criteria). */
  document?: string;
  resolved?: Resolved;
}

export interface FieldFields {
  label: string;
  hint?: string;
  /** A key: never shown, never kept. */
  mask?: boolean;
  value?: string;
  text_max: number;
  resolved?: Resolved;
}

export interface PickerFields {
  title: string;
  options: PromptOption[];
  selected?: string;
  /** Typing filters the rows. */
  filter?: boolean;
  /** It must be answered: no dismiss. */
  required?: boolean;
  wrap?: boolean;
  note?: string;
  /** The picker's own keys, as buttons: answer with option_id and action. */
  actions?: { id: string; label: string }[];
  resolved?: Resolved;
}

// ---------------------------------------------------------------- state parts

export type Mode = "ask" | "auto" | "bypass";

export interface StateParts {
  status: StatusPart;
  live: LivePart;
  panels: PanelPart[];
  input: { suggestion?: string };
  controls: Control[];
  commands: CommandInfo[];
  capabilities: Capabilities;
  queue: QueuedMessage[];
  /** The desktop's own part (DesktopPart): built in the services phase. */
  desktop: DesktopPart;
}

export interface StatusPart {
  title: string;
  folder: string;
  version: string;
  mode: Mode;
  host?: string;
  state: "idle" | "connecting" | "no_model" | "waiting" | "working";
  model?: string;
  provider?: string;
  model_name?: string;
  model_description?: string;
  model_loaded?: boolean;
  context_max?: number;
  reasoning: string;
  context_used?: number;
  compact_at?: number;
  cache_percent?: number;
  /** "writing 42.0 tok/s", "working", "last reply 38.1 tok/s" */
  activity?: string;
  live_tps?: number;
  last_tps?: number;
  prefill_tps?: number;
  ttft_ms?: number;
  week_used_percent?: number;
  week_resets_at?: string;
  week_state?: string;
  week_limit_tokens?: number;
  week_remaining_tokens?: number;
  branch?: string;
  chips?: { text: string; style: "danger" | "warn" | "default" }[];
  logo: "idle" | "working";
  machine?: {
    cpu: string;
    threads: number;
    system: string;
    cpu_load?: number;
    ram_used?: number;
    ram_total?: number;
    gpu?: string;
    gpu_load?: number;
    gpu_mem_used?: number;
    gpu_mem_total?: number;
  };
  hint?: string;
}

export interface LivePart {
  working?: { text: string; started_at: number; answer_now?: "offered" };
  compaction?: { phase: "reading" | "thinking" | "writing"; tokens: number; written: number; summary: number; expected: number };
}

export interface PanelPart {
  id: "tasks" | "running" | "session" | string;
  title: string;
  figure?: string;
  progress?: number;
  rows: { text?: string; mark?: "done" | "doing" | "todo" | "skipped" | "running"; item?: string; label?: string }[];
}

export interface Control {
  /** model, mode, effort, ultracode, filters, agents, submodel, vision */
  name: string;
  label: string;
  type: "select" | "toggle";
  value: string | boolean | null;
  options?: ControlOption[];
  /** Shift+Tab steps it (mode). */
  cycle?: boolean;
  group: "Model" | "Session" | string;
  help?: string;
}

export interface ControlOption {
  value: string;
  label: string;
  description?: string;
  /** Reasoning: how much it thinks, 0-3, drawn as bars. */
  level?: number;
  /** A model's server, when there are several. */
  group?: string;
  /** Loaded on its server, where the server says. */
  loaded?: boolean;
  /** Its figures: context, tools, subagents. */
  meta?: string;
  disabled?: boolean;
}

export interface CommandInfo {
  name: string;
  description: string;
  group: "Work" | "Your commands" | "Session" | "Project" | "Settings" | "Skills" | string;
  aliases?: string[];
  /** "refused": not while Kyro works. */
  while_working?: "refused";
  choices?: { value: string }[];
}

export interface Capabilities {
  attachments: boolean;
  attachment_max: number;
  pastes: boolean;
  queue: boolean;
  after_turn: boolean;
  take_back: boolean;
  cancel_queued: boolean;
  stop_target: boolean;
  answer_now: boolean;
  shell: boolean;
  complete: ("file" | "history")[];
}

export interface QueuedMessage {
  id: string;
  text: string;
  when: "next_step" | "after_step" | "after_turn";
}

/** The desktop's own state part (services phase, S6): what the terminal's
 * sidebar and status bar show that the console's parts do not. */
export interface DesktopPart {
  /** Remote control to the console (/remote-control). */
  remote?: { state: "connecting" | "connected" | "retrying" | "ended"; url?: string; viewers?: number; why?: string };
  /** The folder's git: branch and files not committed. */
  git?: { branch: string; dirty: number; ahead?: number; behind?: number };
  /** The files this session changed, newest first. */
  changed?: { path: string; added: number; removed: number; binary?: boolean; turn?: number }[];
  /** Pictures this session took (screenshots), newest first. */
  pictures?: { path: string; blob?: string; turn?: number; review?: { seen?: string; wrong?: string; missing?: string } }[];
  /** The goal of /goal while one is set. */
  goal?: { text: string; status: string; turns: number; auto: number; criteria: { text: string; met?: boolean; when?: string }[] };
  /** The window title's state: idle, working (with the phase), needs_you, done. */
  title?: { state: "idle" | "working" | "needs_you" | "done"; phase?: string };
  /** The sidebar's tip. */
  tip?: string;
}

// ---------------------------------------------------------------- commands

/** A command to a session (Backend.command). The id is the frontend's own:
 * "d" and a number (newCommandId). */
export type SessionCommand =
  | { type: "send_message"; id: string; text: string; attachments?: FileRefLike[]; pastes?: FileRefLike[]; after_turn?: boolean }
  | { type: "run_command"; id: string; name: string; args?: string }
  | { type: "set_control"; id: string; name: string; value: unknown }
  | {
      type: "answer";
      id: string;
      request_id: string;
      option_id?: string;
      option_ids?: string[];
      action?: string;
      text?: string;
      dismiss?: boolean;
    }
  | { type: "stop"; id: string; target?: string }
  | { type: "take_back"; id: string }
  | { type: "answer_now"; id: string }
  | { type: "complete"; id: string; what: "file" | "history"; query: string }
  | DesktopCommand;

export interface FileRefLike {
  blob: string;
  name: string;
  size: number;
  content_type: string;
  kind: "picture" | "text" | "file";
}

/** The desktop's own commands (services phase, S6); results in command_ack.result. */
export type DesktopCommand =
  | { type: "desktop.changes"; id: string; args?: "turn" | "earlier" | "session" | "uncommitted"; value?: { turn?: number } }
  | { type: "desktop.pictures"; id: string }
  | { type: "desktop.copy"; id: string; args?: string }
  | { type: "desktop.settings"; id: string }
  | { type: "desktop.setting"; id: string; name: string }
  | { type: "desktop.context"; id: string };

export interface DesktopResults {
  "desktop.changes": {
    scope: string;
    turn?: number;
    files: { path: string; added: number; removed: number; binary: boolean; new?: boolean; deleted?: boolean; diff: TextOrBlob }[];
  };
  "desktop.pictures": { pictures: NonNullable<DesktopPart["pictures"]> };
  "desktop.copy": { text: string };
  "desktop.settings": {
    groups: { name: string; rows: { key: string; label: string; value: string; desktop?: "hidden" | "own" }[] }[];
  };
  "desktop.setting": Record<string, never>;
  "desktop.context": { rows: { label: string; tokens: number; detail?: string }[]; used: number; max: number; compact_at?: number };
}

let seq = 0;
/** A new command id: "d" and a number, unique in this window. */
export function newCommandId(): string {
  seq += 1;
  return "d" + seq;
}
