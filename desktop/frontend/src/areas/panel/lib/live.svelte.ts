// The panel's clock and visibility, kept cheap: a clock ticks once a second
// only while something it shows moves and the window is seen; nothing runs
// while idle (docs/desktop/ARCHITECTURE.md 9, design spec 9a).

/** A "now" for elapsed times. Call during a component's setup. It ticks
 * every `every` ms while active() is true and the document is visible;
 * touch() sets it at once (on a frame, or when a row's 8 s run out). */
export function useNow(active: () => boolean, every = 1000) {
  let now = $state(Date.now());
  $effect(() => {
    now = Date.now();
    if (!active()) return;
    let timer: ReturnType<typeof setInterval> | undefined;
    const start = () => {
      if (!timer && !document.hidden) timer = setInterval(() => (now = Date.now()), every);
    };
    const stop = () => {
      if (timer) clearInterval(timer);
      timer = undefined;
    };
    const seen = () => {
      if (document.hidden) stop();
      else {
        now = Date.now();
        start();
      }
    };
    start();
    document.addEventListener("visibilitychange", seen);
    return () => {
      stop();
      document.removeEventListener("visibilitychange", seen);
    };
  });
  return {
    get now() {
      return now;
    },
    touch() {
      now = Date.now();
    },
  };
}

/** Whether the document is hidden (minimised, another tab): animations pause. */
export function useHidden() {
  let hidden = $state(typeof document !== "undefined" && document.hidden);
  $effect(() => {
    const f = () => (hidden = document.hidden);
    document.addEventListener("visibilitychange", f);
    return () => document.removeEventListener("visibilitychange", f);
  });
  return {
    get hidden() {
      return hidden;
    },
  };
}

/** Wakes `f` once, when the soonest of the times passes (a row leaving "just ended"). */
export function wakeAt(times: number[], f: () => void): (() => void) | undefined {
  const future = times.filter((t) => t > Date.now());
  if (!future.length) return;
  const t = setTimeout(f, Math.min(...future) - Date.now() + 20);
  return () => clearTimeout(t);
}
