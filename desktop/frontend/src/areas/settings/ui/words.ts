// The engine's row values as the design writes them (SettingsModels
// board): "Same as main", "Automatic", "Default (high)", "All of it ·
// 256k", "32k", "velo · Kyro console". The engine keeps its terminal words
// (lower case, with what each means); the window says the choice and
// leaves the meaning to the row's line.

import { contextSize } from "../../../lib/ui/context";

/** The first letter in upper case. */
export function capital(s: string): string {
  return s ? s[0].toUpperCase() + s.slice(1) : s;
}

/** "1 plugin", "2 plugins", "no plugins". */
export function count(n: number, one: string, many = one + "s", none = "no " + many): string {
  return n === 0 ? none : `${n} ${n === 1 ? one : many}`;
}

/** "Kyro console/velo" as the design writes it: "velo · Kyro console". */
export function modelWords(v: string): string {
  const m = /^([^/]+)\/(\S+)(.*)$/.exec(v);
  return m ? `${m[2]} · ${m[1]}${m[3]}` : capital(v);
}

/** What the model's server reports of it, from its option's figures
 * ("128K · tools · 1 subagent", the engine's model rows). */
export interface ModelFacts {
  /** Its window, in tokens (0 when not said). */
  window: number;
  tools: boolean;
  /** "1 subagent", "no subagents", "3 subagents" ("" when not said). */
  subagents: string;
}

/** The figures of a model option's meta, read back. */
export function modelFacts(meta: string | undefined): ModelFacts {
  const out: ModelFacts = { window: 0, tools: false, subagents: "" };
  for (const part of (meta ?? "").split(" · ").map((p) => p.trim())) {
    const size = /^(\d+(?:\.\d+)?)\s*([KM])$/i.exec(part);
    if (size) {
      const n = Number(size[1]);
      const big = size[2].toUpperCase() === "M";
      // ContextSize: "128K" is 128 × 1024 when that is what the server said, "32K" 32,000; both read back alike.
      out.window = big ? (Number.isInteger(n) ? n * 1048576 : Math.round(n * 1e6)) : n * 1024;
    } else if (part === "tools") out.tools = true;
    else if (/subagent/.test(part)) out.subagents = part;
  }
  return out;
}

/** A settings row's value as the design writes it. window: the model's
 * own window, for "All of it · 256k". */
export function rowValue(key: string, v: string, window = 0): string {
  const raw = v.trim();
  switch (key) {
    case "model":
      return modelWords(raw);
    case "submodel":
      return /^same as main/i.test(raw) ? "Same as main" : modelWords(raw);
    case "vision":
      return /^automatic/i.test(raw) ? "Automatic" : modelWords(raw);
    case "effort": {
      // "default", "high", "high (not saved)", "default: high" …
      const m = /^default\b[\s:(-]*([a-z-]+)?\)?(.*)$/i.exec(raw);
      if (m) return m[1] && !/^none$/i.test(m[1]) ? `Default (${effortWord(m[1]).toLowerCase()})${m[2]}` : "Default";
      const lvl = /^([a-z-]+)(.*)$/i.exec(raw);
      return lvl ? effortWord(lvl[1]) + lvl[2] : capital(raw);
    }
    case "ctxlimit": {
      const at = /at most (\d+)k/i.exec(raw);
      if (at) return contextSize(Number(at[1]) * 1000);
      return window > 0 ? `All of it · ${contextSize(window)}` : "All of it";
    }
  }
  return capital(raw);
}

/** A reasoning level's name: "xhigh" → "Extra high". */
export function effortWord(level: string): string {
  const l = level.toLowerCase();
  return { xhigh: "Extra high", max: "Max", none: "None", off: "Off", minimal: "Minimal" }[l] ?? capital(l);
}

/** The Subagents at once row: the console's own number (read-only), or
 * the limit chosen ("auto", "0" … "8") and what it comes to now. */
export function agentsValue(raw: string): { console?: string; choice: string; now: string } {
  const v = raw.trim();
  if (/set by the Kyro console/i.test(v)) {
    const n = /^none/i.test(v) ? "None" : capital(v.replace(/\s*·\s*set by the Kyro console.*$/i, ""));
    return { console: `${n} · set by the Kyro console`, choice: "", now: "" };
  }
  const now = /·\s*(.+?)\s+now$/.exec(v)?.[1] ?? /^automatic:\s*(.+)$/.exec(v)?.[1] ?? "";
  if (/^off\b/i.test(v)) return { choice: "0", now: "" };
  const most = /^at most (\d+)/i.exec(v);
  if (most) return { choice: most[1], now };
  return { choice: "auto", now: /as the subagent model/.test(now) ? "" : now };
}
