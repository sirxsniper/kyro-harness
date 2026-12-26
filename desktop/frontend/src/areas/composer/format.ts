// Figures as the composer writes them: tokens (38k, 4.2k), sizes (1.2 KB),
// times (1m 12s), the weekly reset (Mon 09:00), and what the context
// control says. Plain functions, tested in format.test.ts. The ring's
// colour ramp and the token count are lib/ui/context.ts's, so the composer
// and the status bar say the same figure.
import { tokens as count0, windowSize as window0 } from "../../lib/ui/context";

/** 38k, 1.2k, 262k, 1M: a token count, as everywhere in the window (lib/ui). */
export function tokens(n: number | undefined): string {
  if (n === undefined || !isFinite(n)) return "?";
  return count0(n);
}

/** 128k, 256k, 1M: a context window as the engine writes it (lib/ui). */
export function windowSize(n: number | undefined): string {
  if (n === undefined || !isFinite(n) || n <= 0) return "?";
  return window0(n);
}

function trim(s: string): string {
  return s.endsWith(".0") ? s.slice(0, -2) : s;
}

/** 1.2 KB, 260 KB, 3.4 MB. */
export function bytes(n: number | undefined): string {
  if (n === undefined || !isFinite(n)) return "";
  if (n < 1024) return n + " B";
  if (n < 1024 * 1024) {
    const k = n / 1024;
    return (k < 10 ? trim(k.toFixed(1)) : String(Math.round(k))) + " KB";
  }
  const m = n / (1024 * 1024);
  return (m < 10 ? trim(m.toFixed(1)) : String(Math.round(m))) + " MB";
}

/** 18s, 1m 12s, 1h 04m. */
export function elapsed(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  if (s < 60) return s + "s";
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, "0")}s`;
  return `${Math.floor(m / 60)}h ${String(m % 60).padStart(2, "0")}m`;
}

/** 3,000 */
export function count(n: number): string {
  return n.toLocaleString("en-GB");
}

const days = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

/** "Mon 09:00" from an ISO time or Unix ms; the text itself when it is not a time. */
export function resetsAt(when: string | number | undefined): string {
  if (when === undefined || when === "") return "";
  const d = new Date(when);
  if (isNaN(d.getTime())) return String(when);
  return `${days[d.getDay()]} ${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

/** "14:02" */
export function clock(ms: number): string {
  const d = new Date(ms);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

/** What the context control shows: used, the window, the compaction point,
 * and the words for what is left. */
export interface ContextFigures {
  used: number;
  max: number;
  /** The compaction point, or the window's end when there is none. */
  at: number;
  /** 0..1 of the window. */
  fill: number;
  /** Where the tick goes, 0..1 of the window; undefined: no compaction point. */
  tick?: number;
  /** used / at */
  p: number;
  left: number;
  /** "192k left until compaction", "compacts at its next step", "220k left of the window" */
  leftWords: string;
  /** Past the compaction point. */
  over: boolean;
}

export function contextFigures(used = 0, max = 0, compactAt?: number): ContextFigures {
  const hasPoint = !!compactAt && compactAt > 0 && (!max || compactAt < max);
  const at = hasPoint ? compactAt! : max;
  const left = Math.max(0, at - used);
  const over = hasPoint && used >= at;
  let leftWords: string;
  if (over) leftWords = "compacts at its next step";
  else if (hasPoint) leftWords = `${tokens(left)} left until compaction`;
  else leftWords = `${tokens(left)} left of the window`;
  return {
    used,
    max,
    at,
    fill: max > 0 ? Math.min(1, used / max) : 0,
    tick: hasPoint && max > 0 ? compactAt! / max : undefined,
    p: at > 0 ? used / at : 0,
    left,
    leftWords,
    over,
  };
}
