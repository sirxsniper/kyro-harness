// How the transcript is laid out (design spec 7): turns, each a run of
// blocks. Your message is a block; Kyro's work between two lines of its
// own is one reply block (the tile at its top, thinking, text, tool rows
// and the turn's footer under it); notices, dividers and cards stand on
// their own. Consecutive finished reads fold into one "Read 4 files" row;
// an answered permission card's line stays under its row, in the reply.
// Only top-level items show here: an agent's steps are in the work view.

import type { Item } from "../../lib/contract";

export type Entry = { type: "item"; item: Item } | { type: "reads"; id: string; items: Item[] };

export interface Block {
  key: string;
  type: "user" | "reply" | "line";
  entries: Entry[];
  /** A reply block that goes on after a line inside the same turn: the tile is shown once per turn. */
  cont?: boolean;
}

export interface Turn {
  key: string;
  blocks: Block[];
}

const replyKinds = new Set(["reasoning", "assistant_message", "tool_call", "todo", "turn_end", "guide", "agent", "job"]);
const promptKinds = new Set(["permission", "question", "field", "picker"]);
// The tools that ask the user a question from inside their call.
const askers = new Set(["ask_user", "approve_plan", "workflow"]);

function isRead(it: Item): boolean {
  const f = it.fields as { family?: string; status?: string; images?: unknown[]; diff?: unknown };
  return it.kind === "tool_call" && f.family === "read" && f.status === "done" && !f.images?.length && !f.diff;
}

// A turn that only talked (no tool call, no change, nothing still going)
// has no footer: the proof is for turns that did something. Nor has a
// turn stopped before it changed or checked anything: the "Stopped."
// notice under it says all there is (design spec 6f).
function quietEnd(it: Item): boolean {
  if (it.kind !== "turn_end") return false;
  const f = it.fields as { tool_calls?: number; changed?: unknown[]; still_working?: unknown[]; checks?: string; outcome?: string };
  const nothing = !f.changed?.length && !f.still_working?.length && (f.checks === "none" || f.checks === "no_checks" || !f.checks);
  if (f.outcome === "stopped") return nothing;
  return nothing && !f.tool_calls;
}

/** The agent tool's calls whose subagent has its own item in the same turn:
 * a subagent is one row (design spec 7), so the call that started it shows
 * only until its agent item comes. A call pairs with the first agent after
 * it with the same task (or role); an agent the tool's input does not name
 * takes the oldest call still unpaired. */
function startedAgents(top: Item[]): Set<string> {
  const out = new Set<string>();
  let calls: Item[] = [];
  for (const it of top) {
    if (it.kind === "user_message") calls = [];
    else if (it.kind === "tool_call" && (it.fields as { name?: string }).name === "agent") calls.push(it);
    else if (it.kind === "agent" && calls.length) {
      const a = it.fields as { role?: string; task?: string };
      const input = (c: Item) => (c.fields as { input?: { role?: unknown; task?: unknown } }).input ?? {};
      let i = calls.findIndex((c) => !!a.task && input(c).task === a.task);
      if (i < 0) i = calls.findIndex((c) => !!a.role && input(c).role === a.role);
      if (i < 0) i = calls.findIndex((c) => input(c).task === undefined && input(c).role === undefined);
      if (i < 0) continue;
      out.add(calls[i].id);
      calls.splice(i, 1);
    }
  }
  return out;
}

/** The items in the order they read: what a call that asked a question
 * (ask_user, approve_plan, a workflow's agree or checks) showed first (the
 * plan, the criteria, the checks), then the call's row with how it went,
 * then the answer as its line under the row, as a permission's answer
 * stands under the call it allowed. `under` holds those answers. */
function askedThenAnswered(top: Item[]): { order: Item[]; under: Set<string> } {
  const callOf = new Map<string, Item>();
  const used = new Set<string>();
  for (let i = 0; i < top.length; i++) {
    const q = top[i];
    if (q.kind !== "question" || !(q.fields as { resolved?: unknown }).resolved) continue;
    for (let j = i - 1; j >= 0; j--) {
      if (top[j].kind !== "tool_call") continue;
      if (askers.has((top[j].fields as { name?: string }).name ?? "") && !used.has(top[j].id)) {
        callOf.set(q.id, top[j]);
        used.add(top[j].id);
      }
      break;
    }
  }
  const under = new Set(callOf.keys());
  if (!callOf.size) return { order: top, under };
  const order: Item[] = [];
  for (const it of top) {
    if (used.has(it.id)) continue;
    const call = callOf.get(it.id);
    if (call) order.push(call);
    order.push(it);
  }
  return { order, under };
}

/** The engine's line after each workflow call (a workflow_phase with the
 * call's own result, "build · .kyro/plans/flow.md"): the call's row says it
 * already. */
function workflowEchoes(top: Item[]): Set<string> {
  const out = new Set<string>();
  let said = "";
  for (const it of top) {
    const f = it.fields as { name?: string; display?: string; text?: string };
    if (it.kind === "tool_call" && f.name === "workflow") said = (f.display ?? "").trim();
    else if (it.kind === "workflow_phase" && said && (f.text ?? "").trim() === said) out.add(it.id);
  }
  return out;
}

/** The turns and blocks of a transcript's items. */
export function layout(items: Item[], elsewhere: (id: string) => boolean = () => false): Turn[] {
  const turns: Turn[] = [];
  let turn: Turn | undefined;
  let block: Block | undefined;
  const top = items.filter((i) => !i.parent);
  // the welcome of an empty session goes once the conversation starts (a
  // conversation compacted into its summary has started, though no user
  // message may be left)
  const started = top.some((i) => i.kind === "user_message" || i.kind === "compacted");
  // a session's first start sends no welcome item (only /new does): an
  // empty conversation still opens on the welcome
  if (!started && !top.some((i) => i.kind === "welcome" || i.kind === "history")) {
    top.unshift({ id: "welcome", kind: "welcome", fields: {} } as Item);
  }
  // a message sent "after this turn" comes again as the next turn's own
  // message when that turn starts: it shows once, as that turn's
  const queuedRan = new Set<string>();
  const later = new Set<string>();
  for (let i = top.length - 1; i >= 0; i--) {
    const it = top[i];
    if (it.kind !== "user_message") continue;
    const f = it.fields as { text?: string; note?: string };
    const text = f.text ?? "";
    if (/after this turn/.test(f.note ?? "") && later.has(text)) queuedRan.add(it.id);
    else if (!f.note) later.add(text);
  }
  // a refusal: the engine's notice says it ("The model declined to answer:
  // …"), and nothing of the streamed reply shows
  const said = new Set(top.filter((i) => i.kind === "notice").map((i) => String((i.fields as { text?: string }).text ?? "")));
  // the call a permission card asks about: its row is still "writing" (it
  // starts once allowed) and the card shows it, so the row waits unseen;
  // and the call that asks a question (ask_user, approve_plan, a workflow's
  // agree or change): running, its card says what it asks. Each shows
  // again once answered, with how it went.
  const asked = new Set<string>();
  for (let i = 0; i < top.length; i++) {
    const p = top[i];
    if ((p.kind !== "permission" && p.kind !== "question") || (p.fields as { resolved?: unknown }).resolved) continue;
    const tool = (p.fields as { tool?: string }).tool;
    for (let j = i - 1; j >= 0; j--) {
      const f = top[j].fields as { name?: string; status?: string };
      if (top[j].kind !== "tool_call") continue;
      if (p.kind === "question") {
        if (f.status === "running" && askers.has(f.name ?? "")) asked.add(top[j].id);
        break;
      }
      if (f.status === "writing" && (!tool || f.name === tool)) {
        asked.add(top[j].id);
        break;
      }
    }
  }
  // A call that started a subagent or a background job, or wrote the task
  // list, shows once: as that work's own row (live, and it opens the work
  // view) or the Tasks block (✓ ■ □), so its tool row goes. A call that
  // failed keeps its row.
  const agentTitles = new Set(top.filter((i) => i.kind === "agent").map((i) => String((i.fields as { title?: string }).title ?? "")));
  const jobIds = new Set(top.filter((i) => i.kind === "job").map((i) => i.id));
  const hasList = top.some((i) => i.kind === "todo");
  const spawned = (it: Item): boolean => {
    if (it.kind !== "tool_call") return false;
    const f = it.fields as { name?: string; status?: string; display?: string; result?: unknown };
    if (f.status === "error" || f.status === "denied") return false;
    if (f.name === "todo_write") return hasList && f.status === "done";
    const said = `${f.display ?? ""} ${typeof f.result === "string" ? f.result.slice(0, 300) : ""}`;
    if (f.name === "agent") {
      const m = /\bagent (\d+)\b/.exec(said);
      return !!m && agentTitles.has("agent " + m[1]);
    }
    const j = /\bbackground job (\d+)\b/.exec(said);
    return !!j && jobIds.has("job" + j[1]);
  };
  const agentCalls = startedAgents(top);
  const echoes = workflowEchoes(top);
  const { order, under } = askedThenAnswered(top);
  for (const it of order) {
    // a workflow call's "build → critique" again (the console's line,
    // workflowEchoes): the Workflow row and the phase divider say it
    if (queuedRan.has(it.id) || quietEnd(it) || asked.has(it.id) || spawned(it) || agentCalls.has(it.id) || echoes.has(it.id)) continue;
    // secrets kept out of a message: its own line under it says so
    if (it.kind === "notice" && (it.fields as { tag?: string }).tag === "secrets") continue;
    const refusal = (it.fields as { refusal?: string }).refusal;
    if (it.kind === "assistant_message" && refusal && said.has(refusal)) continue;
    if (it.kind === "welcome" && started) continue;
    // the open prompt docks over the composer; answered ones stay as a line,
    // but a picker or a field the user opened and closed (a /rewind, /fork
    // or /memory list left with Esc) changed nothing: no "· Skipped" line
    const answered = (it.fields as { resolved?: { dismissed?: boolean; by?: string } }).resolved;
    if (promptKinds.has(it.kind) && (!answered || ((it.kind === "picker" || it.kind === "field") && (answered.dismissed || answered.by === "cancelled")))) continue;
    // a box Settings, the first run or a dialog drew and answered itself,
    // and what the engine said back to a change made in Settings (shown
    // beside its control there)
    if ((promptKinds.has(it.kind) || it.kind === "notice" || it.kind === "command_output") && elsewhere(it.id)) continue;
    if (it.kind === "user_message" || !turn) {
      turn = { key: it.id, blocks: [] };
      turns.push(turn);
      block = undefined;
    }
    if (it.kind === "user_message") {
      turn.blocks.push({ key: it.id, type: "user", entries: [{ type: "item", item: it }] });
      block = undefined;
      continue;
    }
    // an answered permission card stays as its line under the call it
    // allowed, in the reply's run of rows (the next rows keep their rhythm);
    // so does a question's answer under the call that asked it
    const answer = (it.kind === "permission" || (it.kind === "question" && under.has(it.id))) && block?.type === "reply";
    if ((replyKinds.has(it.kind) && !(it.kind === "guide" && !block)) || answer) {
      if (!block || block.type !== "reply") {
        block = { key: it.id, type: "reply", entries: [], cont: turn.blocks.some((b) => b.type === "reply") };
        turn.blocks.push(block);
      }
      const last = block.entries[block.entries.length - 1];
      if (isRead(it)) {
        if (last?.type === "reads") {
          last.items.push(it);
          continue;
        }
        if (last?.type === "item" && isRead(last.item)) {
          block.entries[block.entries.length - 1] = { type: "reads", id: last.item.id, items: [last.item, it] };
          continue;
        }
      }
      block.entries.push({ type: "item", item: it });
      continue;
    }
    block = { key: it.id, type: "line", entries: [{ type: "item", item: it }] };
    turn.blocks.push(block);
    block = undefined;
  }
  return turns;
}

// ---- how tall a turn draws before it is drawn

/** Lines of about `per` characters a text takes: a blank line half of one. */
function textLines(text: string, per: number): number {
  let n = 0;
  let code = false;
  for (const line of text.split("\n")) {
    if (/^\s*(```|~~~)/.test(line)) {
      code = !code;
      n += 0.6;
      continue;
    }
    // a code block's lines are shorter and never wrap (it scrolls sideways)
    if (code) n += 0.9;
    else n += line.trim() ? Math.ceil(line.length / per) : 0.5;
  }
  return n;
}

const heights = new WeakMap<Item, number>();

function itemLines(it: Item): number {
  const known = heights.get(it);
  if (known !== undefined) return known;
  const f = it.fields as { text?: string; diff?: string; images?: unknown[]; items?: unknown[]; status?: string };
  let n: number;
  switch (it.kind) {
    case "assistant_message":
      n = textLines(String(f.text ?? "").replace(/^\s*<(think|thinking|thought)>[\s\S]*?<\/\1>/i, ""), 95) + 0.6;
      break;
    case "reasoning":
      n = 1.4;
      break;
    case "tool_call":
      n = 1.55 + (f.diff ? 6 : 0) + (f.images?.length ? 9 : 0);
      break;
    case "todo":
      n = 2 + (Array.isArray(f.items) ? f.items.length : 3);
      break;
    case "turn_end":
      n = 2.6;
      break;
    case "agent":
    case "job":
    case "guide":
      n = 2.6;
      break;
    case "history": {
      // a reopened conversation: each exchange's message, replies and line of tools
      const turns = ((it.fields as { turns?: { user?: string; replies?: string[]; tools?: number }[] }).turns ?? []).slice(0, 400);
      n = 2;
      for (const t of turns) {
        n += 1.2 + textLines(String(t.user ?? ""), 95) + (t.tools ? 1 : 0);
        for (const r of t.replies ?? []) n += 0.4 + textLines(String(r), 95);
      }
      break;
    }
    default:
      n = 1.8;
  }
  // a finished item no longer changes: its estimate is kept
  if (f.status !== "running" && f.status !== "writing") heights.set(it, n);
  return n;
}

/** About how tall a turn draws, in lines of the conversation's text (22 px
 * at its 14 px): what a turn that has never been drawn is taken to be
 * (content-visibility skips the turns out of view), so the scrollbar's
 * thumb says about where a long chat is and how long it is. A drawn turn
 * keeps its real size. */
export function turnLines(t: Turn): number {
  let n = 0;
  for (const b of t.blocks) {
    // the gap between blocks
    if (n) n += 0.75;
    if (b.type === "user") {
      const e = b.entries[0];
      const it = e?.type === "item" ? e.item : undefined;
      const f = (it?.fields ?? {}) as { text?: string; attachments?: unknown[]; pastes?: unknown[] };
      const lines = textLines(String(f.text ?? ""), 80);
      // the bubble's padding, the folded long message (8 lines, the fold, 2), the files under it
      n += 1 + Math.min(lines, 11) + (f.attachments?.length || f.pastes?.length ? 1.2 : 0);
    } else if (b.type === "reply") {
      // the tile stands beside the reply's first line: a little room above it
      n += b.cont ? 0 : 0.2;
      for (const e of b.entries) n += e.type === "reads" ? 1.55 : itemLines(e.item);
    } else {
      const e = b.entries[0];
      n += e?.type === "item" ? itemLines(e.item) : 1.8;
    }
  }
  return Math.max(2, Math.round(n * 10) / 10);
}
