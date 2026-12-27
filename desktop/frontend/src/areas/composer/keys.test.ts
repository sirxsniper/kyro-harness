import { describe, expect, it } from "vitest";
import { Draft } from "./draft.svelte";
import { keyName, matches } from "./keys";

const key = (k: string, mods: Partial<Record<"ctrlKey" | "altKey" | "shiftKey" | "metaKey", boolean>> = {}) =>
  ({ key: k, ctrlKey: false, altKey: false, shiftKey: false, metaKey: false, ...mods }) as KeyboardEvent;

describe("the composer's keys", () => {
  it("names a key event as the key table writes it", () => {
    expect(keyName(key("k", { ctrlKey: true }))).toBe("Ctrl+K");
    expect(keyName(key("P", { ctrlKey: true, shiftKey: true }))).toBe("Ctrl+Shift+P");
    expect(keyName(key("ArrowUp", { altKey: true }))).toBe("Alt+ArrowUp");
    expect(keyName(key("."))).toBe(".");
  });

  it("matches an action's default keys and the user's own", () => {
    expect(matches(key(".", { ctrlKey: true }), "options")).toBe(true);
    expect(matches(key("u", { ctrlKey: true }), "attach")).toBe(true);
    expect(matches(key("Tab", { shiftKey: true }), "mode")).toBe(true);
    expect(matches(key("u", { ctrlKey: true }), "attach", { attach: "Ctrl+Shift+A" })).toBe(false);
    expect(matches(key("A", { ctrlKey: true, shiftKey: true }), "attach", { attach: "Ctrl+Shift+A" })).toBe(true);
    // a chord never matches one key
    expect(matches(key("Escape"), "rewind")).toBe(false);
  });
});

describe("the draft", () => {
  it("keeps one chip per file and range, and clears its modes after sending", () => {
    const d = new Draft();
    d.add({ kind: "mention", path: "web/a.css", name: "a.css" });
    d.add({ kind: "mention", path: "web/a.css", name: "a.css" });
    d.add({ kind: "mention", path: "web/a.css", name: "a.css", range: "2-4" });
    expect(d.tray.length).toBe(2);
    d.remove(d.tray[0].id);
    expect(d.tray.length).toBe(1);
    d.mode = "goal";
    d.text = "x";
    d.clear();
    expect(d.mode).toBe("message");
    expect(d.empty).toBe(true);
  });
});
