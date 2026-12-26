// A mock session core: it answers the session protocol's commands with
// scripted events, as a real core would (same frames, same items, same state
// parts), so the whole frontend runs and is tested in a plain browser.
// Scenarios (scenarios/*.ts) add what a message or command makes; each area
// of the frontend owns its own scenario file (docs/desktop/PLAN.md).

import type {
  CommandAckEvent,
  Control,
  CoreFrame,
  Item,
  ItemKind,
  ProtocolEvent,
  SessionCommand,
  StateParts,
} from "../../contract";

export type Emit = (frame: CoreFrame) => void;

/** What a scenario gets: the core's helpers. */
export interface Ctx {
  core: MockCore;
  cmd: SessionCommand;
}

/** A scenario handles a command (returns true) or leaves it to the next. */
export type Scenario = (ctx: Ctx) => boolean | Promise<boolean>;

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

export class MockCore {
  readonly id: string;
  readonly folder: string;
  private emitFrame: Emit;
  private n = 0;
  private turn = 0;
  private items = new Map<string, Item>();
  state: StateParts;
  speed = 1; // 0: no delays (tests)
  private stopped = false;
  scenarios: Scenario[] = [];

  constructor(id: string, folder: string, emit: Emit) {
    this.id = id;
    this.folder = folder;
    this.emitFrame = emit;
    this.state = initialState(folder);
  }

  /** The hello and the first snapshot, as a core starts. */
  start(): void {
    this.emitFrame({ t: "hello", proto: 1, version: "mock", pid: 4242, root: this.folder, home: "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop", blobs: "" });
    const welcome: Item = { id: this.newId("w"), kind: "welcome", fields: { mode: "ask" } };
    this.items.set(welcome.id, welcome);
    this.events({ type: "snapshot", reason: "start", omitted: 0, items: [welcome], state: this.state });
  }

  newId(prefix: string): string {
    this.n += 1;
    return prefix + this.n;
  }

  events(...evs: ProtocolEvent[]): void {
    this.emitFrame({ t: "events", events: evs });
  }

  wait(ms: number): Promise<void> {
    return this.speed === 0 ? Promise.resolve() : sleep(ms * this.speed);
  }

  /** Adds an item; returns its id. */
  add(kind: ItemKind, fields: Record<string, unknown>, parent?: string): string {
    const id = this.newId(kind === "tool_call" ? "t.c" : kind[0]);
    if (this.turn > 0 && fields.turn === undefined) fields = { ...fields, turn: this.turn };
    const it = { id, kind, parent, fields } as Item;
    this.items.set(id, it);
    this.events({ type: "item_add", id, kind, parent, fields });
    return id;
  }

  update(id: string, fields: Record<string, unknown>): void {
    const it = this.items.get(id);
    if (it) Object.assign(it.fields as Record<string, unknown>, fields);
    this.events({ type: "item_update", id, fields });
  }

  /** Streams text into a field, a few words a frame, as a reply is written. */
  async stream(id: string, field: string, text: string, every = 30): Promise<void> {
    const words = text.split(/(\s+)/);
    let chunk = "";
    for (let i = 0; i < words.length; i++) {
      if (this.stopped) return;
      chunk += words[i];
      if (chunk.length > 12 || i === words.length - 1) {
        this.events({ type: "item_append", id, field, text: chunk });
        chunk = "";
        await this.wait(every);
      }
    }
  }

  setState(parts: Partial<StateParts>): void {
    Object.assign(this.state, parts);
    this.events({ type: "state", ...parts });
  }

  status(patch: Partial<StateParts["status"]>): void {
    this.setState({ status: { ...this.state.status, ...patch } });
  }

  ack(cmd: { id: string }, a: Omit<CommandAckEvent, "type" | "command_id">): void {
    this.events({ type: "command_ack", command_id: cmd.id, ...a });
  }

  item(id: string): Item | undefined {
    return this.items.get(id);
  }

  /** A turn: user message, then what run makes, then its end. */
  async runTurn(text: string, run: () => Promise<void>): Promise<void> {
    this.turn += 1;
    this.stopped = false;
    this.add("user_message", { text, from: "terminal", turn: this.turn });
    this.status({ state: "working", logo: "working", activity: "working" });
    this.setState({ live: { working: { text: "Thinking", started_at: Date.now() } } });
    const started = Date.now();
    await run();
    this.setState({ live: {} });
    this.add("turn_end", {
      outcome: this.stopped ? "stopped" : "done",
      checks: "checked",
      evidence: ["npm test: 18 passed"],
      changed: [{ path: "web/settings.css", added: 42, removed: 6, binary: false }],
      tool_calls: 2,
      duration_ms: Date.now() - started,
      write_tps: 318.4,
      tokens_in: 41200,
      tokens_out: 1890,
      suggestion: "run the tests again",
    });
    this.status({ state: "idle", logo: "idle", activity: "last reply 318.4 tok/s", last_tps: 318.4 });
    this.setState({ input: { suggestion: "run the tests again" } });
  }

  stop(): void {
    this.stopped = true;
  }

  get isStopped(): boolean {
    return this.stopped;
  }

  /** Handles a command: the scenarios first, then the core's own answers. */
  async handle(cmd: SessionCommand): Promise<void> {
    for (const s of this.scenarios) {
      if (await s({ core: this, cmd })) return;
    }
    switch (cmd.type) {
      case "set_control":
        this.setControl(cmd.name, cmd.value);
        this.ack(cmd, { status: "accepted", what: "changed" });
        return;
      case "stop":
        if (this.state.status.state !== "working") {
          this.ack(cmd, { status: "refused", what: "refused", message: "Nothing is running." });
          return;
        }
        this.stop();
        this.ack(cmd, { status: "accepted", what: "stopping" });
        return;
      case "take_back":
        this.ack(cmd, { status: "refused", what: "refused", message: "Nothing to take back." });
        return;
      case "answer_now":
        this.ack(cmd, { status: "refused", what: "refused", message: "There is no thinking to cut short now." });
        return;
      case "complete":
        this.ack(cmd, {
          status: "accepted",
          what: "completed",
          completions: ["web/settings.css", "web/settings.js", "tests/settings.test.js", "KYRO.md"]
            .filter((f) => f.includes(cmd.query))
            .map((f) => ({ value: f, label: f.split("/").pop(), detail: f })),
        });
        return;
    }
    this.ack(cmd, { status: "refused", what: "refused", message: "Kyro does not know that command." });
  }

  setControl(name: string, value: unknown): void {
    const controls = this.state.controls.map((c: Control) => (c.name === name ? { ...c, value: value as Control["value"] } : c));
    this.setState({ controls });
    if (name === "mode") this.status({ mode: value as StateParts["status"]["mode"] });
    if (name === "effort") this.status({ reasoning: String(value) });
    // The status bar's chips follow the controls, as the core's do.
    const on = (n: string) => this.state.controls.find((c) => c.name === n)?.value;
    const chips: NonNullable<StateParts["status"]["chips"]> = [];
    if (this.state.status.mode === "bypass") chips.push({ text: "▲ BYPASS", style: "danger", kind: "bypass" });
    if (on("ultracode") === true) chips.push({ text: "ULTRACODE", style: "warn", kind: "ultracode", moving: this.state.status.state === "working" });
    if (on("filters") === false) chips.push({ text: "▲ UNCENSORED", style: "warn", kind: "filters" });
    this.status({ chips });
  }
}

function initialState(folder: string): StateParts {
  const name = folder.split(/[\\/]/).pop() || folder;
  return {
    status: {
      title: "Dark mode for the settings page",
      folder,
      version: "0.1.80",
      mode: "ask",
      state: "idle",
      model: "flash-next",
      provider: "Kyro",
      model_name: "Flash-Next",
      model_loaded: true,
      context_max: 262144,
      context_used: 99614,
      compact_at: 235929,
      cache_percent: 92,
      reasoning: "high",
      activity: "last reply 318.4 tok/s",
      last_tps: 318.4,
      prefill_tps: 5120,
      ttft_ms: 410,
      week_used_percent: 42,
      week_resets_at: "2026-12-28T09:00:00Z",
      branch: "dark-settings",
      chips: [],
      logo: "idle",
      machine: {
        cpu: "AMD Ryzen 9 9950X", threads: 32, system: "Windows 11", host: "MATRIX", cpu_load: 18, ram_used: 44040192000, ram_total: 102005473280,
        gpu: "RTX 5090", gpu_load: 72, gpu_mem_used: 23622320128, gpu_mem_total: 34359738368,
        gpus: [
          { name: "RTX 5090", load: 72, mem_used: 23622320128, mem_total: 34359738368 },
          { name: "RTX 5060 Ti", load: 31, mem_used: 3221225472, mem_total: 17179869184 },
        ],
      },
    },
    live: {},
    panels: [
      { id: "session", title: "Session", rows: [{ label: "Turns", text: "6" }, { label: "Server", text: "Kyro" }, { label: "Context", text: "97K of 256K" }] },
    ],
    input: {},
    controls: [
      {
        name: "model", label: "Model", type: "select", value: "Kyro/flash-next", group: "Model",
        options: [
          { value: "Kyro/flash-next", label: "Flash-Next", description: "Kyro's fast coder", loaded: true, meta: "256K · tools · 3 subagents" },
          { value: "Kyro/nova", label: "Nova", description: "Vision and long reads", loaded: false, meta: "1M · tools · vision" },
          { value: "OpenAI/gpt-5.5", label: "gpt-5.5", group: "OpenAI", meta: "400K · tools · vision" },
        ],
        help: "This session's model. One not loaded on the console asks before it loads.",
      },
      {
        name: "mode", label: "Mode", type: "select", value: "ask", cycle: true, group: "Session",
        options: [
          { value: "ask", label: "Ask", description: "reads freely; asks before every edit and any command that can change something" },
          { value: "auto", label: "Auto", description: "free hand; asks before deleting, pushing, stopping, system changes" },
          { value: "bypass", label: "Bypass", description: "nothing asks, but the always-ask kinds" },
        ],
        help: "This session's mode, as Shift+Tab steps it.",
      },
      {
        name: "effort", label: "Reasoning", type: "select", value: "high", group: "Model",
        options: [
          { value: "default", label: "Default", level: 2, description: "The model's own: medium on Flash-Next" },
          { value: "low", label: "Low", level: 1 },
          { value: "medium", label: "Medium", level: 2 },
          { value: "high", label: "High", level: 2 },
          { value: "xhigh", label: "Extra high", level: 3 },
          { value: "off", label: "Off", level: 0 },
        ],
        help: "This session's reasoning level; Default sends none.",
      },
      { name: "ultracode", label: "Ultracode", type: "toggle", value: false, group: "Model", help: "Extra passes: slower and smarter." },
      { name: "filters", label: "Filter", type: "toggle", value: true, group: "Model", help: "Off: the replies are uncensored." },
      {
        name: "agents", label: "Subagents at once", type: "select", value: "auto", group: "Session",
        options: ["auto", "0", "1", "2", "3", "4", "5", "6", "7", "8"].map((v) => ({ value: v, label: v === "auto" ? "Auto" : v })),
      },
    ],
    commands: [
      { name: "plan", description: "Find out what the work needs, ask you what only you decide, and write a plan to approve", group: "Work", while_working: "refused" },
      { name: "build", description: "Build a plan from .kyro/plans/ with a workflow", group: "Work", while_working: "refused" },
      { name: "goal", description: "Work until a goal is met, the success criteria agreed first", group: "Work", choices: [{ value: "status" }, { value: "pause" }, { value: "resume" }, { value: "clear" }] },
      { name: "review", description: "Fresh-eyes review: verdict, findings by severity, fixes", group: "Work", while_working: "refused" },
      { name: "init", description: "Write KYRO.md for this project", group: "Work", while_working: "refused" },
      { name: "context", description: "What fills the context", group: "Session", aliases: ["status", "cost"] },
      { name: "compact", description: "Summarise older turns now", group: "Session", while_working: "refused" },
      { name: "diff", description: "What changed, file by file", group: "Session", choices: [{ value: "turn" }, { value: "earlier" }, { value: "session" }, { value: "uncommitted" }] },
      { name: "undo", description: "Restore the last turn's files", group: "Session", while_working: "refused" },
      { name: "rewind", description: "Go back to before an earlier message", group: "Session", while_working: "refused" },
      { name: "resume", description: "Open an earlier session", group: "Session", aliases: ["sessions", "history"] },
      { name: "new", description: "Start a clean session", group: "Session", aliases: ["clear"], while_working: "refused" },
      { name: "settings", description: "All settings, changed right here", group: "Settings", aliases: ["config", "permissions"] },
      { name: "model", description: "Switch model, or set the subagent or vision model", group: "Settings", choices: [{ value: "vision" }, { value: "sub" }] },
      { name: "connect", description: "Servers, tools, keys", group: "Settings" },
      { name: "remote-control", description: "Share this session with your Kyro console", group: "Session", aliases: ["rc"], choices: [{ value: "off" }, { value: "status" }] },
    ],
    capabilities: { attachments: true, attachment_max: 20971520, pastes: true, queue: true, after_turn: true, take_back: true, cancel_queued: false, stop_target: true, answer_now: true, shell: true, complete: ["file", "history"] },
    queue: [],
    desktop: {
      conversation: `C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop\\sessions\\${name}-1a2b3c4d\\2026-12-26T09-14-02.jsonl`,
      git: { branch: "dark-settings", dirty: 3 },
      changed: [
        { path: "web/settings.css", added: 42, removed: 6 },
        { path: "web/settings.js", added: 27, removed: 0 },
        { path: "tests/settings.test.js", added: 31, removed: 0 },
      ],
      pictures: [
        { path: "shots/settings-dark.png", sha: "a".repeat(64), turn: 2, tool: "screenshot", note: "the settings page at 1280×800, dark", at: Date.now() - 60_000 },
      ],
      title: { state: "idle" },
      tip: "Tab while Kyro works keeps your message for after this turn.",
    },
  };
  void name;
}
