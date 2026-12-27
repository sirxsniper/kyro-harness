import { describe, expect, it } from "vitest";
import { catalogue, matchCommands, mergeCommands, parseSlash } from "./commands";
import { fuzzy, isLongPaste, lineCount, mention, mentionAt, mentionRuns, splitPath, splitRange } from "./text";

describe("the message box's text", () => {
  it("finds the @ word at the caret", () => {
    expect(mentionAt("check @set", 10)).toEqual({ start: 6, end: 10, query: "set" });
    expect(mentionAt("mail me@host.com", 16)).toBeUndefined();
    expect(mentionAt("@", 1)).toEqual({ start: 0, end: 1, query: "" });
    expect(mentionAt("no mention here", 5)).toBeUndefined();
  });

  it("cuts the text where mentions are, for their chips", () => {
    expect(mentionRuns("check @web/a.css#2-4 and me@host.com")).toEqual([
      { t: "check ", at: false },
      { t: "@web/a.css#2-4", at: true },
      { t: " and me@host.com", at: false },
    ]);
    expect(mentionRuns('@"my docs/a.md" ok')).toEqual([
      { t: '@"my docs/a.md"', at: true },
      { t: " ok", at: false },
    ]);
    expect(mentionRuns("plain")).toEqual([{ t: "plain", at: false }]);
  });

  it("turns long pastes into chips by the terminal's rule", () => {
    expect(isLongPaste("short")).toBe(false);
    expect(isLongPaste("a\tb")).toBe(true);
    expect(isLongPaste("x".repeat(1001))).toBe(true);
    expect(isLongPaste(Array(13).fill("l").join("\n"))).toBe(true);
    expect(isLongPaste(Array(12).fill("l").join("\n"))).toBe(false);
    expect(lineCount("a\nb\n")).toBe(2);
  });

  it("writes mentions with ranges, quoted when needed", () => {
    expect(mention("web\\settings.css", "20-45")).toBe("@web/settings.css#20-45");
    expect(mention("my docs/a.md")).toBe('@"my docs/a.md"');
    expect(splitRange("settings.css#20-45")).toEqual({ path: "settings.css", range: "20-45" });
    expect(splitRange("settings.css")).toEqual({ path: "settings.css" });
  });

  it("matches files, names first", () => {
    const a = fuzzy("web/settings.css", "set")!;
    const b = fuzzy("tests/setup/main.go", "set")!;
    expect(a.score).toBeLessThan(b.score);
    expect(fuzzy("web/settings.css", "zzz")).toBeUndefined();
    const parts = splitPath("web/settings.css", a.hits);
    expect(parts.dir).toBe("web/");
    expect(parts.name[0]).toEqual({ t: "set", hit: true });
  });
});

describe("commands", () => {
  it("parses a typed command", () => {
    expect(parseSlash("/diff session")).toEqual({ name: "diff", args: "session" });
    expect(parseSlash("/btw which file?")).toEqual({ name: "btw", args: "which file?" });
    expect(parseSlash("/usr/bin is a folder")).toBeUndefined();
    expect(parseSlash("hello")).toBeUndefined();
  });

  it("puts exact names first, then names, then other tools' names", () => {
    const list = mergeCommands(undefined);
    const names = matchCommands(list, "re").map((m) => m.cmd.name);
    expect(names.slice(0, 7)).toEqual(["review", "reload", "redo", "rewind", "remote-control", "resume", "repomap"]);
    expect(names).toContain("name"); // rename
    expect(matchCommands(list, "clear")[0].cmd.name).toBe("new");
  });

  it("shows ultracode and filter only when offered, and the session's own commands", () => {
    expect(mergeCommands(undefined).some((c) => c.name === "ultracode")).toBe(false);
    const list = mergeCommands([
      { name: "ultracode", description: "x", group: "Settings" },
      { name: "release", description: "Cut a release from main", group: "Your commands" },
      { name: "skill:git", description: "Commits", group: "Skills" },
      { name: "plan", description: "p", group: "Work", while_working: "refused" },
    ]);
    expect(list.some((c) => c.name === "ultracode")).toBe(true);
    expect(list.find((c) => c.name === "release")?.group).toBe("Your commands");
    expect(list.find((c) => c.name === "plan")?.waits).toBe(true);
    expect(matchCommands(list, "").some((m) => m.cmd.group === "Skills")).toBe(true);
    expect(matchCommands(list, "g").some((m) => m.cmd.name === "skill:git")).toBe(false);
    expect(matchCommands(list, "sk").some((m) => m.cmd.name === "skill:git")).toBe(true);
    expect(catalogue.length).toBeGreaterThan(40);
  });
});
