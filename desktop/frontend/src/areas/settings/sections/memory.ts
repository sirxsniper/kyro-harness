// Settings › Memory's own logic (SPEC 7.3): which notes a choice of chips
// asks for, the kinds' words, and the lines of a note and a machine.

import type { MemoryHost, MemoryNote, MemoryRequest } from "../../../lib/contract";
import { count } from "../ui/words";

/** The search chips: this project and yours (both by default), or every project's. */
export interface Chips {
  project: boolean;
  yours: boolean;
  all: boolean;
}

/** The scope a choice of chips asks for (no project: yours only). */
export function scopeOf(c: Chips, hasProject: boolean): NonNullable<MemoryRequest["scope"]> {
  if (c.all) return "all";
  if (!hasProject) return "user";
  if (c.project && c.yours) return "";
  if (c.project) return "project";
  return "user";
}

/** A chip pressed: All projects stands alone; This project and Yours go together, never both off. */
export function press(c: Chips, which: keyof Chips): Chips {
  if (which === "all") return c.all ? { project: true, yours: true, all: false } : { project: false, yours: false, all: true };
  const next = { ...c, all: false, [which]: !c[which] };
  if (c.all) return { project: which === "project", yours: which === "yours", all: false };
  if (!next.project && !next.yours) return c;
  return next;
}

const kinds: Record<string, string> = {
  user: "About you",
  host: "Machine",
  project: "Project",
  decision: "Decision",
  command: "Command",
  reference: "Reference",
  note: "Note",
};

/** A note's kind in words. */
export function kindWord(kind: string): string {
  return kinds[kind] ?? (kind ? kind[0].toUpperCase() + kind.slice(1) : "Note");
}

/** The kinds the filter offers, with "Every kind" first. */
export const kindOptions = [{ value: "", label: "Every kind" }, ...Object.entries(kinds).map(([value, label]) => ({ value, label }))];

/** "28 Dec 12:15" (this year), "28 Dec 2025" (another). */
export function day(t: number, now = Date.now()): string {
  if (!t) return "";
  const d = new Date(t);
  const same = d.getFullYear() === new Date(now).getFullYear();
  return d.toLocaleDateString("en-GB", { day: "numeric", month: "short", ...(same ? {} : { year: "numeric" }) }) + (same ? " " + d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" }) : "");
}

/** Where a note is: yours, this project's, or another project's (by its folder's name). */
export function noteWhere(n: MemoryNote): string {
  if (n.scope === "user") return "yours";
  if (n.readOnly) return (n.folder || n.project).split(/[\\/]/).pop() || "another project";
  return "this project";
}

/** A note's date line: "saved 28 Dec 12:15 by Kyro", "changed 28 Dec 14:02 · saved by Kyro", with who saved it. */
export function noteWhen(n: MemoryNote, now = Date.now()): string {
  const by = n.source === "model" ? "by Kyro" : n.source === "auto" ? "by itself" : "";
  if (n.updated) return `changed ${day(n.updated, now)}` + (by ? ` · saved ${by}` : "");
  return `saved ${day(n.saved, now)}` + (by ? " " + by : "");
}

/** What a change said, beside its caption: one line, a long note shortened (an error says all). */
export function saidLine(text: string, level: string): string {
  const t = text.replace(/\s+/g, " ").trim();
  return level === "error" || t.length <= 140 ? t : t.slice(0, 139).trimEnd() + "…";
}

/** What turning sharing with Kyro Code off leaves with Kyro Code, asked before it is turned off (and said in Settings ›
 * Skills while it is off): nothing is deleted, and turning it on again brings it back. */
export function unshareWords(notes = 0, imports = 0): string {
  const kept = [notes ? count(notes, "note") : "", imports ? count(imports, "skill added from a link", "skills added from links") : ""].filter(Boolean);
  const one = kept.length === 1 && (notes || imports) === 1;
  const what = kept.length ? `Kyro Code's ${kept.join(" and its ")} ${one ? "stays" : "stay"} with Kyro Code` : "What Kyro Code keeps stays with Kyro Code";
  return `Kyro Desktop will use its own memory and skills. ${what}: nothing is deleted, and turning this on again brings them back here.`;
}

/** How many notes and machines a page shows: memory may hold 2,000 notes and 200 machines with 30 visits each, which
 * the section drew all at once (40,000 elements, a long task at each focus of the window). Show more brings the next. */
export const notePage = 50;
export const hostPage = 20;

/** A machine's line: its container, users (each left out when its label says it already), when it was last used and
 * from which projects. */
export function hostLine(h: MemoryHost, now = Date.now()): string {
  const parts: string[] = [];
  const label = (h.label || "").toLowerCase();
  if (h.ct && !label.includes(`ct ${h.ct}`.toLowerCase())) parts.push(`CT ${h.ct}${h.via ? " on " + h.via : ""}`);
  const users = h.users.filter((u) => !label.includes(`(${u.toLowerCase()})`) && !label.includes(`${u.toLowerCase()}@`));
  if (users.length) parts.push(users.join(", "));
  if (h.last) parts.push("last used " + day(h.last, now));
  const projects = h.projects.map((p) => p.split(/[\\/]/).pop()).filter(Boolean);
  if (projects.length) parts.push("in " + projects.slice(0, 3).join(", ") + (projects.length > 3 ? ` and ${projects.length - 3} more` : ""));
  return parts.join(" · ");
}

/** The names a machine goes by besides its label (aliases, ssh names). */
export function hostAliases(h: MemoryHost): string[] {
  return h.aliases.filter((a) => !h.label.toLowerCase().includes(a.toLowerCase()));
}
