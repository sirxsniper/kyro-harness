import { describe, expect, it } from "vitest";
import type { DesktopChecklist, DesktopChecklistItem } from "../../../lib/contract";
import { auditWords, checkable, checklistBox, checklistChip, checklistGroups, itemMark, itemNote } from "./checklist";

const item = (o: Partial<DesktopChecklistItem>): DesktopChecklistItem => ({ id: "X.a", text: "x", must: true, asked: false, kind: "cmd", proof: "test", status: "open", ...o });

const list = (o: Partial<DesktopChecklist> = {}): DesktopChecklist => ({
  line: "1/4 must · next AUTH.hash",
  locked: true,
  active: true,
  done: false,
  counts: { must: 4, proven: 1, open: 2, stale: 1, blocked: 0, skipped: 0, for_you: 0, nice: 1, left_out: 0 },
  items: [
    item({ id: "BOOK.make", status: "proven", evidence: "`npm test` passed" }),
    item({ id: "AUTH.hash", kind: "code", proof: "file and line" }),
    item({ id: "UI.look", status: "stale", kind: "shot", proof: "pictures, wide and narrow" }),
    item({ id: "DATA.save", why: "failed" }),
    item({ id: "UI.themes", must: false, kind: "shot", proof: "pictures" }),
  ],
  left_out: [],
  ...o,
});

describe("the Work tab's checklist", () => {
  it("marks each item by Kyro's status, not the model's word", () => {
    expect(itemMark(item({ status: "proven" }))).toBe("done");
    expect(itemMark(item({ status: "stale" }))).toBe("waiting");
    expect(itemMark(item({ status: "blocked" }))).toBe("stopped");
    expect(itemMark(item({ status: "skipped" }))).toBe("skipped");
    expect(itemMark(item({ status: "for you" }))).toBe("todo");
    expect(itemMark(item({ why: "failed" }))).toBe("failed");
    expect(itemMark(item({}))).toBe("todo");
  });

  it("says how an item stands, else how it is proven", () => {
    expect(itemNote(item({ status: "proven", evidence: "pictures #3 #4" }))).toEqual({ text: "proven: pictures #3 #4", tone: "ok" });
    expect(itemNote(item({ status: "proven", evidence: "`npm test -- booking` passed" })).text).toBe("proven: npm test -- booking passed");
    expect(itemNote(item({ status: "blocked", why: "needs your router" })).text).toBe("blocked: needs your router");
    expect(itemNote(item({ status: "stale" })).tone).toBe("warn");
    expect(itemNote(item({ status: "for you", proof: "for you to check" })).text).toBe("for you to check");
    expect(itemNote(item({ status: "for you", kind: "shot", proof: "pictures, wide and narrow" })).text).toBe("for you to check · pictures, wide and narrow");
    expect(itemNote(item({ why: "failed" })).text).toBe("its check failed · test");
    expect(itemNote(item({ why: "not researched" })).text).toBe("not researched · test");
    expect(itemNote(item({ proof: "file and line" }))).toEqual({ text: "file and line", tone: "" });
  });

  it("puts what needs work first: failed, then changed since the proof, then open; proven ones apart; nice ones apart", () => {
    const g = checklistGroups(list());
    expect(g.todo.map((i) => i.id)).toEqual(["DATA.save", "UI.look", "AUTH.hash"]);
    expect(g.proven.map((i) => i.id)).toEqual(["BOOK.make"]);
    expect(g.nice.map((i) => i.id)).toEqual(["UI.themes"]);
    const b = checklistGroups(list({ items: [item({ id: "A" }), item({ id: "B", status: "blocked" })] }));
    expect(b.todo.map((i) => i.id)).toEqual(["B", "A"]);
  });

  it("says the list's state in its chip, and the audit in words", () => {
    expect(checklistChip(list())).toEqual({ text: "locked", tone: "info" });
    expect(checklistChip(list({ locked: false })).text).toBe("draft");
    expect(checklistChip(list({ active: false })).text).toBe("kept for later");
    expect(checklistChip(list({ done: true, audit: "passed" }))).toEqual({ text: "done · audited", tone: "ok" });
    expect(checklistChip(list({ counts: { ...list().counts, blocked: 1 } })).tone).toBe("warn");
    expect(auditWords("")).toEqual({ text: "", tone: "" });
    expect(auditWords("passed").tone).toBe("ok");
    expect(auditWords("reopened 2").text).toBe("A fresh audit reopened 2 items.");
    expect(auditWords("reopened 1").text).toBe("A fresh audit reopened 1 item.");
    expect(auditWords("not run: subagents are off").text).toBe("Audit not run: subagents are off.");
  });

  it("counts for-you items out of what Kyro can check", () => {
    expect(checkable(list({ counts: { ...list().counts, must: 10, for_you: 2 } }))).toBe(8);
  });
});

// checklist.Render(Box) as the plan box carries it (internal/checklist/render.go).
const box = [
  "24 must · 2 nice · 1 left out",
  "Asked",
  "- BOOK.make  A visitor books a bike for a day · test: `npm test -- booking`",
  "- ADM.bikes  The owner adds, edits and removes bikes · pictures, wide and narrow",
  "Needed",
  "- T.backup  A restore point of the database · test, before any change: `pg_dump -f before.sql shop` (the owner said yes)",
  "- AUTH.hash  Passwords are hashed with a slow hash · file and line",
  "Nice: UI.themes, SEO.meta",
  "Left out: AUTH.mail (no email: the admin resets passwords)",
  "Assumed: one shop, one owner",
  "Checked for what is missing by a fresh reviewer.",
].join("\n");

describe("the plan box's checklist", () => {
  it("reads Kyro's box: counts, groups, each item's proof and command, nice, left out and notes", () => {
    const b = checklistBox("Checklist (locked when you approve the plan)", box)!;
    expect(b.locked).toBe(false);
    expect(b.counts).toBe("24 must · 2 nice · 1 left out");
    expect(b.groups.map((g) => g.name)).toEqual(["Asked", "Needed"]);
    expect(b.groups[0].items[0]).toEqual({ id: "BOOK.make", text: "A visitor books a bike for a day", proof: "test", cmd: "npm test -- booking", why: "" });
    expect(b.groups[0].items[1]).toEqual({ id: "ADM.bikes", text: "The owner adds, edits and removes bikes", proof: "pictures, wide and narrow", cmd: "", why: "" });
    expect(b.groups[1].items[0]).toEqual({ id: "T.backup", text: "A restore point of the database", proof: "test, before any change", cmd: "pg_dump -f before.sql shop", why: "the owner said yes" });
    expect(b.groups[1].items[1].proof).toBe("file and line");
    expect(b.nice).toEqual(["UI.themes", "SEO.meta"]);
    expect(b.leftOut).toBe("AUTH.mail (no email: the admin resets passwords)");
    expect(b.notes).toEqual(["Assumed: one shop, one owner", "Checked for what is missing by a fresh reviewer."]);
  });

  it("knows a locked box, keeps a bracket inside a command, and leaves other sections alone", () => {
    const b = checklistBox("Checklist (locked)", "3 must · 0 nice · 0 left out\nNeeded\n- T.ok  Works · test: `node -e \"x()\"`")!;
    expect(b.locked).toBe(true);
    expect(b.groups[0].items[0]).toMatchObject({ cmd: 'node -e "x()"', why: "" });
    expect(checklistBox("Checks", box)).toBeUndefined();
    expect(checklistBox("Checklist", "just words")).toBeUndefined();
  });
});
