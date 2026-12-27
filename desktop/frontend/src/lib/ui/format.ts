// Plain words for times, sizes and paths, as the design writes them.

/** Milliseconds as "4.1s", "3m 41s", "1h 02m". */
export function duration(ms: number | undefined): string {
  if (ms === undefined || ms === null || !isFinite(ms) || ms < 0) return "";
  if (ms < 1000) return (ms / 1000).toFixed(1) + "s";
  if (ms < 60_000) return (Math.round(ms / 100) / 10).toFixed(1) + "s";
  const s = Math.floor(ms / 1000);
  if (s < 3600) return `${Math.floor(s / 60)}m ${String(s % 60).padStart(2, "0")}s`;
  return `${Math.floor(s / 3600)}h ${String(Math.floor((s % 3600) / 60)).padStart(2, "0")}m`;
}

/** A time before now as "now", "4m", "2h", "1d", "3w". */
export function ago(at: number | undefined, now = Date.now()): string {
  if (!at) return "";
  const s = Math.max(0, (now - at) / 1000);
  if (s < 60) return "now";
  if (s < 3600) return Math.floor(s / 60) + "m";
  if (s < 86400) return Math.floor(s / 3600) + "h";
  if (s < 86400 * 14) return Math.floor(s / 86400) + "d";
  return Math.floor(s / (86400 * 7)) + "w";
}

/** Bytes as "1.2 KB", "260 KB", "1.4 MB". */
export function bytes(n: number | undefined): string {
  if (!n && n !== 0) return "";
  if (n < 1024) return n + " B";
  if (n < 1024 * 1024) return (n < 10240 ? (n / 1024).toFixed(1) : Math.round(n / 1024)) + " KB";
  return (n / 1024 / 1024).toFixed(1) + " MB";
}

/** A reset time as the status bar says it: "Mon 09:00" (an ISO time), or
 * the words as given. */
export function resetsAt(s: string | undefined): string {
  if (!s) return "";
  const d = new Date(s);
  if (!/\d{4}-\d{2}-\d{2}/.test(s) || isNaN(d.getTime())) return s;
  return d.toLocaleDateString("en-GB", { weekday: "short" }) + " " + d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
}

/** The weekly allowance is used up: messages wait for the reset (the
 * composer's limit note says it, once). */
export function weekLimited(status: { week_used_percent?: number; week_state?: string } | undefined): boolean {
  return !!status && ((status.week_used_percent ?? 0) >= 100 || /limit|reached|exhausted/i.test(status.week_state ?? ""));
}

/** A notice of why no model is chosen (the engine's connect step: tag
 * no_model, or the connection that found no such model): the row over the
 * message box says it while no model is chosen. */
export function noModelNotice(f: { code?: string; tag?: string }): boolean {
  return f.tag === "no_model" || f.code === "no_model" || f.code === "connect_failed";
}

/** The last part of a path, either slash. */
export function basename(p: string | undefined): string {
  if (!p) return "";
  const parts = p.split(/[\\/]+/).filter(Boolean);
  return parts[parts.length - 1] ?? p;
}

/** A folder's name for the rail and titles. */
export function folderName(p: string | undefined): string {
  return basename(p) || p || "";
}
