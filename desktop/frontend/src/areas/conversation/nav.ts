// The ways through a long conversation (Conversation.svelte): which move a
// key asks for, and which of your messages is the previous or the next one.

export type Move = "top" | "end" | "pageUp" | "pageDown" | "prev" | "next";

/** The message box as a key finds it: its text and the caret. */
export interface Box {
  value: string;
  start: number;
  end: number;
}

function same(want: string, name: string): boolean {
  if (!want || want.includes(" ")) return false;
  return (
    want
      .split("+")
      .map((p) => (p.length === 1 ? p.toUpperCase() : p))
      .join("+") === name
  );
}

/** The move a key (named as keyName names it: "Ctrl+Home") asks of the
 * conversation, with the keys in the chat (box undefined) or in the message
 * box; "" when the key is not the chat's. Ctrl ↑ and ↓ are the user's own
 * keys for the previous and next message (prefs.keys). From the box, Page
 * Up and Down only from its first and last line, Ctrl Home and End only
 * with the caret already at the draft's start or end (an empty box is
 * both), and Home and End are the caret's: a draft keeps its own keys. */
export function chatMove(name: string, box: Box | undefined, keys: { prev: string; next: string }): Move | "" {
  if (same(keys.prev, name)) return "prev";
  if (same(keys.next, name)) return "next";
  const atStart = !box || (box.start === 0 && box.end === 0);
  const atEnd = !box || (box.start === box.value.length && box.end === box.value.length);
  switch (name) {
    case "Ctrl+Home":
      return atStart ? "top" : "";
    case "Ctrl+End":
      return atEnd ? "end" : "";
    case "Home":
      return box ? "" : "top";
    case "End":
      return box ? "" : "end";
    case "PageUp":
      return !box || !box.value.slice(0, box.start).includes("\n") ? "pageUp" : "";
    case "PageDown":
      return !box || !box.value.slice(box.end).includes("\n") ? "pageDown" : "";
  }
  return "";
}

/** Of your messages' tops (px from the view's top, in order), the one to
 * bring under the view's top: the last above it going back, the first
 * below it going on; -1 when there is none. A message a little under the
 * place it is brought to (up to 12 px: the chat's own top padding) counts
 * as there already. */
export function pickMessage(tops: number[], dir: -1 | 1, at = 12): number {
  if (dir < 0) {
    for (let i = tops.length - 1; i >= 0; i--) if (tops[i] < at - 4) return i;
    return -1;
  }
  return tops.findIndex((t) => t > at + 12);
}
