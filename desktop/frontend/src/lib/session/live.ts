// What a running turn is doing now, read from its newest items, for the
// words that say it (the activity strip, the status bar).

import type { Item } from "../contract";

/** The model is thinking now: the turn's newest item is a thought still
 * streaming, or a reply streaming its reasoning as a leading <think> block
 * not closed yet (the engine says "working" then: it marks only reasoning
 * sent apart as thinking). */
export function thinksNow(items: Item[]): boolean {
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.parent) continue;
    if (it.kind === "reasoning") return !(it.fields as { done?: boolean }).done;
    if (it.kind === "assistant_message") {
      const f = it.fields as { text?: string; done?: boolean };
      if (f.done) return false;
      const m = /^\s*<(think|thinking|thought)>/i.exec(String(f.text ?? ""));
      return !!m && !new RegExp(`</${m[1]}>`, "i").test(String(f.text));
    }
    return false;
  }
  return false;
}
