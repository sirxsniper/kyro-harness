// Settings › Memory's own logic (SPEC 7.3): which notes a choice of chips
// asks for, the kinds' words, and the lines of a note and a machine.

import type { MemoryHost, MemoryNote, MemoryRequest } from "../../../lib/contract";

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

/** A note's date line: "saved 28 Dec 12:15", "changed 28 Dec 14:02", with who saved it. */
export function noteWhen(n: MemoryNote, now = Date.now()): string {
  const by = n.source === "model" ? " by Kyro" : n.source === "auto" ? " by itself" : "";
  return n.updated ? `changed ${day(n.updated, now)}` : `saved ${day(n.saved, now)}${by}`;
}

/** Keeps the notes of one kind ("" every kind). */
export function ofKind(notes: MemoryNote[], kind: string): MemoryNote[] {
  return kind ? notes.filter((n) => n.kind === kind) : notes;
}

/** A machine's line: its container, users, when it was last used and from which projects. */
export function hostLine(h: MemoryHost, now = Date.now()): string {
  const parts: string[] = [];
  if (h.ct) parts.push(`CT ${h.ct}${h.via ? " on " + h.via : ""}`);
  if (h.users.length) parts.push(h.users.join(", "));
  if (h.last) parts.push("last used " + day(h.last, now));
  const projects = h.projects.map((p) => p.split(/[\\/]/).pop()).filter(Boolean);
  if (projects.length) parts.push("in " + projects.slice(0, 3).join(", ") + (projects.length > 3 ? ` and ${projects.length - 3} more` : ""));
  return parts.join(" · ");
}

/** The names a machine goes by besides its label (aliases, ssh names). */
export function hostAliases(h: MemoryHost): string[] {
  return h.aliases.filter((a) => !h.label.toLowerCase().includes(a.toLowerCase()));
}
