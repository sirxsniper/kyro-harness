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
// has no footer: the proof is for turns that did something.
function quietEnd(it: Item): boolean {
  if (it.kind !== "turn_end") return false;
  const f = it.fields as { tool_calls?: number; changed?: unknown[]; still_working?: unknown[]; checks?: string; outcome?: string };
  return !f.tool_calls && !f.changed?.length && !f.still_working?.length && (f.checks === "none" || f.checks === "no_checks" || !f.checks) && (f.outcome ?? "done") === "done";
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
  for (const it of top) {
    if (queuedRan.has(it.id) || quietEnd(it) || asked.has(it.id) || spawned(it)) continue;
    // a workflow call's "build → critique" again (the console's line): the
    // Workflow row and the phase divider say it
    if (it.kind === "workflow_phase") continue;
    // secrets kept out of a message: its own line under it says so
    if (it.kind === "notice" && (it.fields as { tag?: string }).tag === "secrets") continue;
    const refusal = (it.fields as { refusal?: string }).refusal;
    if (it.kind === "assistant_message" && refusal && said.has(refusal)) continue;
    if (it.kind === "welcome" && started) continue;
    // the open prompt docks over the composer; answered ones stay as a line
    if (promptKinds.has(it.kind) && !(it.fields as { resolved?: unknown }).resolved) continue;
    // a picker the user opened and closed (a /rewind, /fork or /memory list
    // left with Esc) changed nothing: no "· Skipped" line for it
    if (it.kind === "picker") {
      const r = (it.fields as { resolved?: { dismissed?: boolean; by?: string } }).resolved;
      if (r?.dismissed || r?.by === "cancelled") continue;
    }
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
    // allowed, in the reply's run of rows (the next rows keep their rhythm)
    const answer = it.kind === "permission" && block?.type === "reply";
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
