// When a thought shows (design spec 4, Thinking fold): Hidden never; Full
// open unless closed; Collapsed only a thought of 10 s or more (or one the
// user opened, Ctrl T included). The fold and its reply share this rule, so
// a thought that shows nothing takes no room in the reply.

export type ThinkingMode = "collapsed" | "full" | "hidden";

const opened = new Map<string, number>();
const took = new Map<string, number>();

/** How long a thought streamed inside the reply (a leading <think> block)
 * took, as the window saw it open and close; undefined while it streams or
 * when the window never saw it open (a reopened conversation). */
export function inlineTook(key: string, closed: boolean): number | undefined {
  const t = took.get(key);
  if (t !== undefined) return t;
  if (!closed) {
    if (!opened.has(key)) opened.set(key, performance.now());
    return undefined;
  }
  const at = opened.get(key);
  if (at === undefined) return undefined;
  opened.delete(key);
  const ms = Math.round(performance.now() - at);
  took.set(key, ms);
  return ms;
}

/** shown: the fold shows whatever the thought's length, once it is done (a
 * reply with no words but this thought). */
export function thoughtShows(mode: ThinkingMode, text: string, done: boolean, tookMs: number | undefined, userOpen: boolean | undefined, shown = false): boolean {
  if (mode === "hidden" || !/\S/.test(text)) return false;
  const open = userOpen ?? mode === "full";
  return open || (tookMs ?? 0) >= 10_000 || (shown && done) || (!done && userOpen !== undefined);
}
