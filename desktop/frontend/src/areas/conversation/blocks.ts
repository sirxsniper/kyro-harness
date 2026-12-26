// How the transcript is laid out (design spec 7): turns, each a run of
// blocks. Your message is a block; Kyro's work between two lines of its
// own is one reply block (the tile at its top, thinking, text, tool rows
// and the turn's footer under it); notices, dividers and cards stand on
// their own. Consecutive finished reads fold into one "Read 4 files" row.
// Only top-level items show here: an agent's steps are in the work view.

import type { Item } from "../../lib/contract";

export type Entry = { type: "item"; item: Item } | { type: "reads"; id: string; items: Item[] };

export interface Block {
  key: string;
  type: "user" | "reply" | "line";
  entries: Entry[];
}

export interface Turn {
  key: string;
  blocks: Block[];
}

const replyKinds = new Set(["reasoning", "assistant_message", "tool_call", "todo", "turn_end", "guide", "agent", "job"]);
const promptKinds = new Set(["permission", "question", "field", "picker"]);

function isRead(it: Item): boolean {
  const f = it.fields as { family?: string; status?: string; images?: unknown[]; diff?: unknown };
  return it.kind === "tool_call" && f.family === "read" && f.status === "done" && !f.images?.length && !f.diff;
}

/** The turns and blocks of a transcript's items. */
export function layout(items: Item[]): Turn[] {
  const turns: Turn[] = [];
  let turn: Turn | undefined;
  let block: Block | undefined;
  const top = items.filter((i) => !i.parent);
  // the welcome of an empty session goes once the conversation starts
  const started = top.some((i) => i.kind === "user_message");
  for (const it of top) {
    if (it.kind === "welcome" && started) continue;
    // the open prompt docks over the composer; answered ones stay as a line
    if (promptKinds.has(it.kind) && !(it.fields as { resolved?: unknown }).resolved) continue;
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
    if (replyKinds.has(it.kind) && !(it.kind === "guide" && !block)) {
      if (!block || block.type !== "reply") {
        block = { key: it.id, type: "reply", entries: [] };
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
