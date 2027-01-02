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
  history: Base & {
    turns: {
      user: string;
      replies: string[];
      tools: number;
      /** When it was sent (unix ms), when the session knows. */ at?: number;
      /** What the turn's calls made (Kyro Cloud's pictures and songs), from the log. */
      media?: HistoryMedia[];
    }[];
    earlier: number;
    /** What calls made that are not in the turns shown (a compaction took them, or turns past the 50 shown): "Earlier in this conversation". */
    earlier_media?: HistoryMedia[];
  };
  user_message: Base & {
    text: string;
    /** When it was sent (unix ms). */
    at?: number;
    from: "terminal" | "remote";
    note?: string;
    shell?: boolean;
    private?: boolean;
    command_id?: string;
    attachments?: BlobRef[];
    pastes?: BlobRef[];
  };
  assistant_message: Base & { text?: string; done: boolean; refusal?: string; /** A first draft: Kyro asked for the reply again, and the next reply says it all again (folded). */ draft?: boolean };
  reasoning: Base & { text: string; done: boolean; took_ms?: number };
  tool_call: Base & ToolCallFields;
  notice: Base & {
    text: string;
    level: Level;
    /** queued, stopped, taken_back, carry_on, weekly_limit, hook, bypass, mode (Ask and Auto said), no_model, secrets, goal, background … */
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
export type ToolFamily = "command" | "read" | "edit" | "write" | "search" | "web" | "agent" | "mcp" | "media" | "other";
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
  /** Per images item: the animation (a GIF) a still stands for, null for a still picture (Kyro Cloud's animate). The viewer plays it; the row shows the still. */
  moving?: (BlobRef | null)[];
  /** The songs the call made (Kyro Cloud's make_song): file-backed, local to this computer. */
  audio?: AudioClipRef[];
  /** The files the call made (family media). */
  saved?: string[];
  duration_ms?: number;
  exit_code?: number;
  reason?: string;
}

/** A song a call made: its file at /kd/blob/<clip.blob> (served with ?type=<mime>), its title, length, style and lyrics, and its file on disk. */
export interface AudioClipRef {
  clip: BlobRef;
  mime: string;
  title?: string;
  duration_ms?: number;
  style?: string;
  lyrics?: TextOrBlob;
  path?: string;
}

/** A file a reopened conversation's call made, as its history shows it: a picture (with the animation it stands for in moving) or a song; missing when its file is gone or changed since; not_loaded past the newest 200. */
export interface HistoryMedia {
  kind: "picture" | "song";
  picture?: BlobRef;
  moving?: BlobRef;
  clip?: BlobRef;
  name: string;
  path?: string;
  title?: string;
  mime?: string;
  duration_ms?: number;
  width?: number;
  height?: number;
  style?: string;
  lyrics?: TextOrBlob;
  missing?: boolean;
  not_loaded?: boolean;
  /** The tool that made it, when (Unix ms, from the log) and in which turn of the history (from 1; none: earlier):
   * the viewer's When and From. */
  tool?: string;
  at?: number;
  turn?: number;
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
  /** /rewind's and /fork's options: the turn of the message it is (from 1), as the user message's own `turn` says it. */
  turn?: number;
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
  /** suggestion: the likely next message (Tab takes it); back: a message
   * Kyro hands back to the box (a rewind, a fork from before it), numbered
   * so the same words handed back again are taken again. */
  input: { suggestion?: string; back?: { text: string; n: number } };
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
  /** kind: what the chip is, to make it a button by (bypass, ultracode, filters,
   * goal, jobs, agents, checks); moving: Ultracode's wave moves (thinking on). */
  chips?: {
    text: string;
    style: "danger" | "warn" | "default";
    kind?: "bypass" | "ultracode" | "filters" | "goal" | "jobs" | "agents" | "checks" | string;
    moving?: boolean;
  }[];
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
    /** Every GPU, the first one `gpu` above. */
    gpus?: { name: string; load?: number; mem_used?: number; mem_total?: number }[];
    /** The computer's name. */
    host?: string;
  };
  /** Your status command's first line (Settings › Appearance › Status bar command): the status bar's right. */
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

/** The desktop's own state part (the core's internal/tui/desktop_state.go):
 * what the terminal's sidebar, title and status bar show that the console's
 * parts do not. Sent only to Kyro Desktop's window. */
export interface DesktopPart {
  /** The session's conversation (its log file): it changes with /new, /resume, /fork. */
  conversation: string;
  /** Remote control to the console (/remote-control), while it is on. */
  remote?: { state: "connecting" | "connected" | "retrying" | "ended" | string; url?: string; viewers?: number; why?: string };
  /** The folder's git: branch and files not committed (-1: not known yet). */
  git?: { branch: string; dirty: number };
  /** The files this session changed (anyone's changes, as the snapshots see them), newest first. */
  changed: { path: string; added: number; removed: number; binary?: boolean }[];
  /** Pictures this session's tools took (screenshots) and Kyro Cloud made, newest first: show /kd/blob/<sha>. */
  pictures: DesktopPicture[];
  /** Kyro Cloud for this account, as the console last said (Settings › Models' card; the model picker's "Kyro Cloud" group comes with the model list). */
  cloud?: DesktopCloud;
  /** The goal of /goal while one is set. */
  goal?: {
    text: string;
    /** agreeing, active, paused, blocked, met, not_met, stopped */
    status: string;
    turns: number;
    auto: number;
    why?: string;
    criteria: { text: string; proves?: string; last?: "pass" | "fail" | string; met?: boolean; when?: string }[];
  };
  /** The locked checklist of a big task, once locked (internal/tui/desktop_checklist.go): Kyro's own view of it. */
  checklist?: DesktopChecklist;
  /** The window title's state: idle, working (with the phase), needs_you (a
   * box waits), done (a turn ended while the window did not show it). */
  title: { state: "idle" | "working" | "needs_you" | "done"; phase?: string };
  /** The sidebar's tip (a new one each turn). */
  tip: string;
  /** The bench running now, or the last one (/bench): its test, its folder,
   * what it does now; once ended, how (outcome), its score and whether it
   * was stopped. */
  bench?: {
    name: string;
    category?: string;
    prompt: string;
    folder: string;
    started_at: number;
    ended_at?: number;
    doing?: string;
    tool_calls?: number;
    outcome?: string;
    score?: number;
    stopped?: boolean;
    /** What it has done: its latest steps (at most 30), oldest first. */
    steps?: { tool: string; summary: string; error?: boolean; auto?: boolean }[];
    /** What it came to, once ended, in the result card's words. */
    came_to?: { score?: string; files: string; checks: string; last_run: string };
  };
}

/** The locked checklist (docs/checklist.md): what must be true when the
 * work is done, each item ticked only by Kyro once proven. The window only
 * shows it; /checklist off drops it. */
export interface DesktopChecklist {
  /** "9/24 must · 1 blocked · next AUTH.reset" */
  line: string;
  locked: boolean;
  /** The build started (a list kept with a plan for later waits). */
  active: boolean;
  done: boolean;
  /** "you", "Kyro (no one to ask)", "Kyro (no plan)" */
  by?: string;
  /** "" (not run), "passed", "reopened N", "not run: <why>" */
  audit?: string;
  /** How it was checked for what is missing before the lock. */
  reviewed?: string;
  /** The plan file it came with. */
  plan?: string;
  counts: { must: number; proven: number; open: number; stale: number; blocked: number; skipped: number; for_you: number; nice: number; left_out: number };
  items: DesktopChecklistItem[];
  left_out: { id: string; why: string }[];
  /** Kyro added, moved to nice, assumed ("Assumed: …"), reviewer notes. */
  notes?: string[];
  /** Proposals that did not apply (no one could answer). */
  unapplied?: string[];
}

export interface DesktopChecklistItem {
  id: string;
  text: string;
  must: boolean;
  /** The user asked for it (else the work needs it). */
  asked: boolean;
  /** cmd, run, shot, code, user */
  kind: string;
  /** How it is proven, in words ("test", "pictures, wide and narrow"). */
  proof: string;
  /** open, proven, stale (changed since its proof), blocked, skipped, "for you" */
  status: "open" | "proven" | "stale" | "blocked" | "skipped" | "for you" | string;
  cmd?: string;
  /** Blocked, skipped, reopened or not researched: why. */
  why?: string;
  /** What proved it. */
  evidence?: string;
  /** The pages read that it rests on. */
  sources?: string[];
  /** A before item proven only after the first change. */
  late?: boolean;
  /** When it was proven (RFC 3339). */
  at?: string;
}

/** Kyro Cloud for this account (the desktop part's cloud). no_console: no Kyro console is set up (the card is hidden). */
export interface DesktopCloud {
  state: "on" | "off" | "off_all" | "signed_out" | "key_console" | "not_set_up" | "unreachable" | "no_console";
  /** The console it comes through (its server's name). */
  console?: string;
  /** Why it is not on, in the console's or Kyro's words. */
  line?: string;
  /** Its chat models (Sparky). */
  chat?: string[];
  pictures?: boolean;
  songs?: boolean;
  /** Where its pictures and songs are saved for this project. */
  folder?: string;
  /** The songs' licence ("Personal use only (music made with ACE Music)."). */
  licence?: string;
}

export interface DesktopPicture {
  /** Its file ("" for a picture kept only in the conversation). */
  path?: string;
  /** Its SHA-256: /kd/blob/<sha>. */
  sha: string;
  turn: number;
  /** The tool that took it (screenshot, browser…). */
  tool: string;
  /** What it shows, as the tool said. */
  note?: string;
  /** Unix ms. */
  at: number;
  /** For a picture Kyro keeps as proof of the work (the screenshot tool's):
   * its number as the model is told it (#3), what it is of, its size, whether
   * the model reviewed it (seen:, wrong:, missing: in its reply), and why it
   * is no proof (covered, cut, …) when it is not. */
  number?: number;
  place?: string;
  size?: string;
  /** It shows the whole page (a full-page picture, or a page that fits the view). */
  full?: boolean;
  reviewed?: boolean;
  no_proof?: string;
  /** What the model wrote of it in its review, one line each as written
   * (the Pictures tab's Seen, Wrong, Missing); absent until it reviewed it. */
  review?: { seen: string; wrong: string; missing: string };
  /** "made": a picture Kyro Cloud made (never proof of the work). */
  kind?: "made";
  /** For a made animation: the GIF its still stands for (the viewer plays it). */
  moving?: string;
  /** Its file's name. */
  name?: string;
}

// ---------------------------------------------------------------- commands

/** A command to a session (Backend.command). The id is the frontend's own:
 * "d", the window's mark and a number (newCommandId). */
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

/** The desktop's own commands (the core runs them for Kyro Desktop's window
 * alone; a console page's are refused); results in command_ack.result. */
export type DesktopCommand =
  /** What /diff shows. earlier: value.turn is an index of result.turns. */
  | { type: "desktop.changes"; id: string; args?: "turn" | "earlier" | "session" | "uncommitted"; value?: { turn?: number } }
  | { type: "desktop.pictures"; id: string }
  /** What /copy copies: "" the last reply, "2" the one before, "code" its code blocks, "code 2" the second. */
  | { type: "desktop.copy"; id: string; args?: string }
  | { type: "desktop.settings"; id: string }
  /** Opens a /settings row's own picker or field (status "prompt"). */
  | { type: "desktop.setting"; id: string; name: string }
  | { type: "desktop.context"; id: string }
  /** A background job's log (name: its item, "job4"): its last 5,000 lines. */
  | { type: "desktop.job_log"; id: string; name: string }
  /** The transcript and state again, as a snapshot (a window opened on a running session). */
  | { type: "desktop.resync"; id: string }
  /** The desktop part now (as the state carries it). */
  | { type: "desktop.state"; id: string }
  /** What the session loaded: MCP servers, skills, hooks, guides, plugins, commands, agents, memory notes, code intelligence. */
  | { type: "desktop.extensions"; id: string }
  /** A memory note added (value: text, scope user or project (default), kind, subject), changed (name: its id, value.text)
   * or deleted (name), as /memory does; ids as desktop.extensions gives them (u-…, p-…). The Memory section (backend
   * memory) works with no session; this one says it in the conversation. */
  | { type: "desktop.memory"; id: string; args: "add" | "change" | "delete"; name?: string; value?: { text: string; scope?: "user" | "project"; kind?: string; subject?: string } }
  /** A permission rule added (Settings › Permission rules › Add a rule): args what the user wrote (a command's start, a tool, a file
   * pattern, or a rule as the settings file writes it), name the scope (yours, project: shared, local: this project on this computer). */
  | { type: "desktop.rule"; id: string; args: string; name?: "yours" | "project" | "local"; value?: { effect: "allow" | "ask" | "deny" } }
  /** The settings with no /settings row of their own: read (get), one set
   * (set, name, value: goal_turns number, codemode boolean, formatters
   * {".py": "black -q {file}"}, mcp_tools auto/direct/on_demand,
   * other_skills [folder], hook_add {event, match, command}, hook_remove
   * {event, index}, rule_add {pattern, effect allow/ask/deny, scope
   * yours/project}), or how a permission pattern reads (describe, value: the
   * pattern). */
  | { type: "desktop.config"; id: string; args: "get" | "set" | "describe"; name?: string; value?: unknown }
  /** Kyro Cloud's folder for pictures and songs (the desktop part's cloud.folder), made when it is not there yet:
   * Settings' Show folder before anything was made. Refused when Kyro Cloud is not on. */
  | { type: "desktop.cloud_folder"; id: string };

/** desktop.config's result: those settings as they are now. */
export interface DesktopConfig {
  goal_turns: number;
  codemode: boolean;
  /** Format after edits (its own /settings row too). */
  format: boolean;
  formatters: Record<string, string>;
  mcp_tools: "auto" | "direct" | "on_demand";
  /** skills: how many this session loaded from it (-1: no folder Kyro reads). */
  other_skills: { path: string; skills: number }[];
  /** Your own hooks (settings.json), by event; index is its place in the event's list. */
  hooks: { event: string; index: number; match?: string; command: string }[];
  idle_compact_minutes: number;
  idle_compact_percent: number;
  /** How the Kyro console lists this computer (prefs.deviceName, else the engine's own). */
  device: string;
}

export interface DesktopResults {
  "desktop.changes": {
    /** turn, earlier, session, uncommitted */
    scope: string;
    /** "this turn", "an earlier turn", "this session", "not committed yet" */
    name?: string;
    /** The turn shown (an index of turns), for turn and earlier. */
    turn?: number;
    files: {
      path: string;
      /** git's letter: A added, D deleted, M changed, R moved, C copied */
      status?: string;
      old?: string;
      added: number;
      removed: number;
      binary: boolean;
      new?: boolean;
      deleted?: boolean;
      /** The change as tool_call diffs carry it: "numbered" lines ("+12 text", "-12 text", " 12 text", " … " where a hunk begins). Word highlights: compare a - line with the + line after it. */
      diff: TextOrBlob;
      diff_format: "numbered";
      /** Changed lines left out of diff. */
      cut?: number;
      notes?: string[];
      /** Someone else changed it too, between Kyro's turns. */
      outside?: boolean;
    }[];
    /** Files past the ones listed. */
    more?: number;
    added?: number;
    removed?: number;
    /** This session's turns (for "earlier"), oldest first. */
    turns: { index: number; text: string; when: number; files: number; undone: boolean; open: boolean }[];
    notes?: string[];
    note?: string;
  };
  "desktop.pictures": { pictures: DesktopPicture[] };
  "desktop.copy": { text: string };
  "desktop.settings": {
    /** Model, Behaviour, Screen, Connections, Safety: /settings' rows. desktop "hidden": a terminal row
     * the window does not show; "own": the window has its own (prefs). */
    groups: { name: string; rows: { key: string; label: string; value: string; desktop?: "hidden" | "own" }[] }[];
  };
  "desktop.setting": Record<string, never>;
  "desktop.context": {
    rows: { key: "system" | "summary" | "conversation" | "tools" | "free"; label: string; tokens: number }[];
    used: number;
    max: number;
    compact_at?: number;
    largest?: string[];
    window_from_server?: boolean;
    cache_percent?: number;
    instructions?: string;
    model?: string;
    subagents?: string;
    server?: string;
    sandbox?: string;
    waits?: { at: number; agent: string; took_ms: number; why: string }[];
  };
  "desktop.state": DesktopPart;
  /** The log's last lines (at most 5,000), and whether it has lines before them. */
  "desktop.job_log": { lines: string[]; earlier: boolean };
  "desktop.extensions": DesktopExtensions;
  "desktop.memory": { memory: DesktopExtensions["memory"] };
  /** The rules saved, as the settings file writes them (a file pattern is one for reading, writing and editing it). */
  "desktop.rule": { rules: string[]; effect: string; scope: string };
  /** get and set: the settings now; describe: {reads} instead. */
  "desktop.config": DesktopConfig & { reads?: string };
  /** The folder, there now. */
  "desktop.cloud_folder": { folder: string };
}

/** What a session loaded besides the engine (desktop.extensions), as /mcp,
 * /skills, /hooks and /plugins show it. Adding and removing plugins and MCP
 * servers is the backend's (plugin, mcpServer); /reload loads a change. */
export interface DesktopExtensions {
  mcp: {
    name: string;
    /** user, project, plugin <name> */
    source: string;
    transport: "stdio" | "http" | string;
    /** Its command line or address, keys masked. */
    target: string;
    state: "connecting" | "connected" | "failed" | "off";
    tools: string[];
    error?: string;
    /** Where a program's own output goes. */
    log?: string;
    took_ms?: number;
    signed_in?: boolean;
    /** It refused Kyro: signing in may help (/mcp login). */
    needs_sign_in?: boolean;
  }[];
  /** source: built-in, user, project, plugin <name>, other (<folder>). state as the settings have it now (on, off,
   * user-only: started by the user only); after_reload: what the loaded list says until the session reloads; bundle,
   * origin (kyro, claude, anthropic, pi, dsh, agents, other) and from (the link) as the import's record says. */
  skills: {
    name: string;
    description: string;
    source: string;
    dir: string;
    state?: "on" | "off" | "user-only";
    after_reload?: "on" | "off";
    bundle?: string;
    origin?: string;
    from?: string;
    hidden?: boolean;
  }[];
  /** By event (pre_tool, post_tool, tool_failed, session_start, user_prompt, pre_compact, agent_end, stop, attention, session_end). */
  hooks: { event: string; what: string; tool: boolean; hooks: { command: string; match?: string; plugin?: string }[] }[];
  guides: { name: string; when: string; source: string; file: string }[];
  plugins: {
    name: string;
    version: string;
    description: string;
    scope: "user" | "project";
    state: "on" | "off" | "problem" | "replaced";
    dir: string;
    /** "2 skills, 1 command, 1 hook" */
    adds: string;
    runs_programs: boolean;
    skills: string[];
    commands: string[];
    mcp: string[];
    hooks: number;
    themes: string[];
    warnings: string[];
    problem?: string;
    /** Turned on or off since the start: what /reload makes it. */
    after_reload?: "on" | "off";
  }[];
  /** source: built-in, user, project, plugin <name> */
  commands: { name: string; description: string; source: string }[];
  agents: { name: string; description: string; path: string; edits: boolean; model?: string }[];
  /** Yours and this project's memory notes, newest first (saved, updated: Unix ms; ids u-… yours, p-… this project's). */
  memory: { id: string; text: string; saved: number; updated?: number; scope?: "user" | "project"; kind?: string; subject?: string; hosts?: string[] }[];
  /** The language servers Kyro knows (code intelligence), and whether one is installed. */
  code: { name: string; lang: string; installed: boolean; command: string }[];
  /** The folder is not trusted: its own extensions wait for that. */
  untrusted: boolean;
  dirs: { plugins: string; skills: string; commands: string; agents: string; project_plugins: string };
}

let seq = 0;
// This window's own mark: every window gets every session's frames, so two
// windows' "d1" would take each other's results.
const windowMark = Math.random().toString(36).slice(2, 8);
/** A new command id: "d", this window's mark and a number, unique across
 * the app's windows. */
export function newCommandId(): string {
  seq += 1;
  return "d" + windowMark + "." + seq;
}
