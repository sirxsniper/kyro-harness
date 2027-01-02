// The locked checklist as the Work tab shows it (docs/checklist.md): Kyro's
// own view from the desktop part, never the model's word. The window reads
// it; only /checklist off (the Drop button) changes anything.

import type { DesktopChecklist, DesktopChecklistItem } from "../../../lib/contract";

/** The Mark state of an item: ✓ proven, a still dot when it changed since
 * its proof, ✗ when its last check failed, ■ blocked, – skipped, ○ to do
 * (also for you to check). */
export function itemMark(it: DesktopChecklistItem): string {
  switch (it.status) {
    case "proven":
      return "done";
    case "stale":
      return "waiting";
    case "blocked":
      return "stopped";
    case "skipped":
      return "skipped";
  }
  return it.status === "open" && it.why === "failed" ? "failed" : "todo";
}

/** What the line under an item says: how it stands, else how it is proven. */
export function itemNote(it: DesktopChecklistItem): { text: string; tone: "" | "warn" | "ok" } {
  switch (it.status) {
    case "proven":
      // Kyro writes a command in its evidence between backticks ("`npm test` passed"); the line shows it plainly
      return { text: it.evidence ? "proven: " + it.evidence.replace(/`/g, "") : "proven", tone: "ok" };
    case "stale":
      return { text: "changed since its proof: proven again at the next check", tone: "warn" };
    case "blocked":
      return { text: "blocked" + (it.why ? ": " + it.why : ""), tone: "warn" };
    case "skipped":
      return { text: "skipped with your OK", tone: "" };
    case "for you":
      // a user item's proof is already "for you to check"; a picture item no browser here can take says what it needs
      return { text: it.proof.startsWith("for you") ? it.proof : "for you to check · " + it.proof, tone: "" };
  }
  if (it.why === "failed") return { text: "its check failed · " + it.proof, tone: "warn" };
  return { text: (it.why ? it.why + " · " : "") + it.proof, tone: it.why ? "warn" : "" };
}

/** The chip beside the head. */
export function checklistChip(l: DesktopChecklist): { text: string; tone: "ok" | "info" | "warn" } {
  if (!l.locked) return { text: "draft", tone: "info" };
  if (l.counts.blocked > 0) return { text: "blocked", tone: "warn" };
  if (l.done) return { text: l.audit === "passed" ? "done · audited" : "done", tone: "ok" };
  if (!l.active) return { text: "kept for later", tone: "info" };
  return { text: "locked", tone: "info" };
}

/** The audit in words ("" when it has not run). */
export function auditWords(audit: string | undefined): { text: string; tone: "" | "ok" | "warn" } {
  const a = (audit ?? "").trim();
  if (!a) return { text: "", tone: "" };
  if (a === "passed") return { text: "A fresh audit agreed with every item.", tone: "ok" };
  const m = /^reopened (\d+)/.exec(a);
  if (m) return { text: `A fresh audit reopened ${m[1]} ${m[1] === "1" ? "item" : "items"}.`, tone: "warn" };
  if (a.startsWith("not run")) return { text: "Audit " + a + ".", tone: "" };
  return { text: "Audit: " + a + ".", tone: "" };
}

/** How many must items Kyro can check (the bar's whole): for-you items are the user's. */
export function checkable(l: DesktopChecklist): number {
  return Math.max(0, l.counts.must - l.counts.for_you);
}

/** The must items still to do (in list order, the blocked and failed
 * first, then those that changed since their proof), those proven, and
 * the nice ones. */
export function checklistGroups(l: DesktopChecklist): { todo: DesktopChecklistItem[]; proven: DesktopChecklistItem[]; nice: DesktopChecklistItem[] } {
  const rank = (it: DesktopChecklistItem) => (it.status === "blocked" ? 0 : it.why === "failed" ? 1 : it.status === "stale" ? 2 : it.status === "open" ? 3 : 4);
  const must = l.items.filter((it) => it.must);
  const todo = must.filter((it) => it.status !== "proven").sort((a, b) => rank(a) - rank(b));
  return { todo, proven: must.filter((it) => it.status === "proven"), nice: l.items.filter((it) => !it.must) };
}

// ---------------------------------------------------------------- the plan box

export interface BoxItem {
  id: string;
  text: string;
  proof: string;
  cmd: string;
  why: string;
}

export interface ChecklistBox {
  /** "Checklist (locked when you approve the plan)" */
  title: string;
  locked: boolean;
  /** "24 must · 3 nice · 2 left out" */
  counts: string;
  groups: { name: string; items: BoxItem[] }[];
  nice: string[];
  leftOut: string;
  /** The other lines: assumptions, notes, how it was checked. */
  notes: string[];
}

/** A plan's Checklist section as Kyro renders it (checklist.Render(Box)):
 * its counts, the Asked and Needed groups ("- ID  text · proof: `cmd` (why)"),
 * the Nice and Left out lines and the notes. undefined when the body is not one. */
export function checklistBox(title: string, body: string): ChecklistBox | undefined {
  if (!/^checklist\b/i.test(title.trim())) return undefined;
  const box: ChecklistBox = { title: title.trim(), locked: /\(locked\)/i.test(title), counts: "", groups: [], nice: [], leftOut: "", notes: [] };
  let group: { name: string; items: BoxItem[] } | undefined;
  for (const raw of body.replace(/\r/g, "").split("\n")) {
    const line = raw.trim();
    if (!line) continue;
    if (!box.counts && /^\d+ must\b/.test(line)) {
      box.counts = line;
      continue;
    }
    if (/^(asked|needed)$/i.test(line)) {
      group = { name: line, items: [] };
      box.groups.push(group);
      continue;
    }
    const item = /^[-*]\s+(\S+)\s+(.*)$/.exec(line);
    if (item && group) {
      group.items.push(boxItem(item[1], item[2]));
      continue;
    }
    if (/^nice:/i.test(line)) {
      box.nice = line
        .replace(/^nice:\s*/i, "")
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
      continue;
    }
    if (/^left out:/i.test(line)) {
      box.leftOut = line.replace(/^left out:\s*/i, "");
      continue;
    }
    group = undefined;
    box.notes.push(line);
  }
  return box.groups.length || box.counts ? box : undefined;
}

function boxItem(id: string, rest: string): BoxItem {
  let text = rest.trim();
  let why = "";
  const w = /\s\(([^()]*)\)$/.exec(text);
  // a bracket after an even number of backticks is the why, not the command's own
  if (w && (text.slice(0, w.index).split("`").length - 1) % 2 === 0) {
    why = w[1];
    text = text.slice(0, w.index);
  }
  let cmd = "";
  const c = /:\s*`([^`]*)`$/.exec(text);
  if (c) {
    cmd = c[1];
    text = text.slice(0, c.index);
  }
  let proof = "";
  const dot = text.lastIndexOf(" · ");
  if (dot >= 0) {
    proof = text.slice(dot + 3).trim();
    text = text.slice(0, dot);
  }
  return { id, text: text.trim(), proof, cmd, why };
}
