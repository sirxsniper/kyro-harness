// Words and figures the panel shows: times, token counts, paths, days. Plain
// functions (no framework), so the tests and every component share them.

/** "18s", "1m 02s", "4m 10s", "1h 03m"; "" for a negative or missing span. */
export function duration(ms: number | undefined): string {
  if (ms === undefined || !Number.isFinite(ms) || ms < 0) return "";
  const s = Math.floor(ms / 1000);
  if (s < 60) return s + "s";
  const m = Math.floor(s / 60);
  if (m < 60) return m + "m " + String(s % 60).padStart(2, "0") + "s";
  const h = Math.floor(m / 60);
  return h + "h " + String(m % 60).padStart(2, "0") + "m";
}

/** A step's time as tool rows say it: "0.3s", "4.1s", then "18s", "1m 02s". */
export function stepDuration(ms: number | undefined): string {
  if (ms === undefined || !Number.isFinite(ms) || ms < 0) return "";
  if (ms < 10_000) return (ms / 1000).toFixed(1) + "s";
  return duration(ms);
}

/** How long a session has run: "just started", "38m", "1h 03m". */
export function sessionAge(ms: number): string {
  if (!Number.isFinite(ms) || ms < 60_000) return "just started";
  return duration(ms).replace(/ \d+s$/, "");
}

/** A coarser span for ages in lists: "now", "41s", "4m", "2h", "3d". */
export function age(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return "";
  const s = Math.floor(ms / 1000);
  if (s < 5) return "now";
  if (s < 60) return s + "s";
  const m = Math.floor(s / 60);
  if (m < 60) return m + "m";
  const h = Math.floor(m / 60);
  if (h < 48) return h + "h";
  return Math.floor(h / 24) + "d";
}

/** Token counts as the status bar says them: "940", "38k", "412k", "1.21M". */
export function tokens(n: number | undefined): string {
  if (n === undefined || !Number.isFinite(n)) return "";
  if (n < 1000) return String(Math.round(n));
  if (n < 1_000_000) {
    const k = n / 1000;
    return (k < 10 ? k.toFixed(1).replace(/\.0$/, "") : Math.round(k)) + "k";
  }
  return (n / 1_000_000).toFixed(2).replace(/0$/, "").replace(/\.0$/, "") + "M";
}

/** A whole number with thousands separators: "2,431". */
export function num(n: number | undefined): string {
  if (n === undefined || !Number.isFinite(n)) return "";
  return Math.round(n).toLocaleString("en-GB");
}

/** "1 file", "3 files". */
export function plural(n: number, one: string, many = one + "s"): string {
  return n + " " + (n === 1 ? one : many);
}

/** The last part of a path, either slash. */
export function baseName(p: string): string {
  const parts = p.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] ?? p;
}

/** A path relative to root when it is inside it (slashes kept as given). */
export function relativePath(p: string, root?: string): string {
  if (!root) return p;
  const norm = (s: string) => s.replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase();
  const r = norm(root);
  const n = p.replace(/\\/g, "/");
  if (n.toLowerCase().startsWith(r + "/")) return n.slice(r.length + 1);
  return p;
}

/** A path shortened from the front, its end kept: "…/web/settings.css". */
export function endOfPath(p: string, max = 40): string {
  if (p.length <= max) return p;
  const parts = p.split(/([\\/])/);
  let out = "";
  for (let i = parts.length - 1; i >= 0; i--) {
    const next = parts[i] + out;
    if (next.length + 2 > max && out) break;
    out = next;
  }
  if (out.length > max) out = out.slice(out.length - max + 1);
  // The path's own separator after the "…" (a Windows path keeps "\").
  const sep = p.includes("\\") ? "\\" : "/";
  return "…" + (out.startsWith("/") || out.startsWith("\\") ? out : sep + out);
}

const days = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** "15:04" in the local time. */
export function clockTime(at: number): string {
  const d = new Date(at);
  return String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0");
}

/** "Mon 2 Jan" */
export function dayName(at: number): string {
  const d = new Date(at);
  return `${days[d.getDay()]} ${d.getDate()} ${months[d.getMonth()]}`;
}

/** "Mon 2 Jan 15:04" */
export function dayTime(at: number): string {
  return dayName(at) + " " + clockTime(at);
}

function dayStart(at: number): number {
  const d = new Date(at);
  d.setHours(0, 0, 0, 0);
  return d.getTime();
}

/** The day group a time falls in, as the sessions list heads them: "Today", "Yesterday", "Mon 21 Dec". */
export function dayGroup(at: number, now = Date.now()): string {
  const diff = Math.round((dayStart(now) - dayStart(at)) / 86_400_000);
  if (diff <= 0) return "Today";
  if (diff === 1) return "Yesterday";
  return dayName(at);
}

/** "2h ago", "just now", "3d ago". */
export function ago(at: number, now = Date.now()): string {
  const a = age(now - at);
  if (!a) return "";
  return a === "now" ? "just now" : a + " ago";
}

/** A text's first line, cut at max characters with an ellipsis. */
export function firstLine(text: string, max = 120): string {
  const line = (text.split(/\r?\n/).find((l) => l.trim() !== "") ?? "").trim();
  return line.length > max ? line.slice(0, max - 1).trimEnd() + "…" : line;
}

/** Bytes as "2.4 KB", "1.2 MB". */
export function bytes(n: number): string {
  if (n < 1024) return n + " B";
  if (n < 1024 * 1024) return (n / 1024).toFixed(1).replace(/\.0$/, "") + " KB";
  return (n / 1024 / 1024).toFixed(1).replace(/\.0$/, "") + " MB";
}

/** A workflow phase's name as the window says it. */
export function phaseName(name: string): string {
  const known: Record<string, string> = { build: "Build", critique: "Critique", review: "Review", fix: "Fix", final_checks: "Final checks", done: "Done" };
  return known[name] ?? name.replace(/_/g, " ").replace(/^./, (c) => c.toUpperCase());
}
