import { describe, expect, it } from "vitest";
import { chatMove, pickMessage } from "./nav";

const keys = { prev: "Ctrl+ArrowUp", next: "Ctrl+ArrowDown" };

describe("the chat's keys", () => {
  it("from the chat: Home and Ctrl Home the top, End and Ctrl End the latest, Page Up and Down a screen, Ctrl ↑ and ↓ the messages", () => {
    expect(["Home", "Ctrl+Home", "End", "Ctrl+End", "PageUp", "PageDown", "Ctrl+ArrowUp", "Ctrl+ArrowDown"].map((k) => chatMove(k, undefined, keys))).toEqual([
      "top",
      "top",
      "end",
      "end",
      "pageUp",
      "pageDown",
      "prev",
      "next",
    ]);
    expect(chatMove("ArrowUp", undefined, keys)).toBe("");
    expect(chatMove("A", undefined, keys)).toBe("");
  });

  it("from an empty message box: all but Home and End, which are the caret's", () => {
    const empty = { value: "", start: 0, end: 0 };
    expect(["Home", "Ctrl+Home", "End", "Ctrl+End", "PageUp", "PageDown", "Ctrl+ArrowUp", "Ctrl+ArrowDown"].map((k) => chatMove(k, empty, keys))).toEqual([
      "",
      "top",
      "",
      "end",
      "pageUp",
      "pageDown",
      "prev",
      "next",
    ]);
  });

  it("a draft keeps its own keys: Ctrl Home and End move the caret first, Page Up and Down only from the first and last line", () => {
    const draft = "first line\nsecond line";
    const mid = { value: draft, start: 3, end: 3 };
    expect(chatMove("Ctrl+Home", mid, keys)).toBe("");
    expect(chatMove("Ctrl+End", mid, keys)).toBe("");
    // the caret at the draft's start or end: the second press is the chat's
    expect(chatMove("Ctrl+Home", { value: draft, start: 0, end: 0 }, keys)).toBe("top");
    expect(chatMove("Ctrl+End", { value: draft, start: draft.length, end: draft.length }, keys)).toBe("end");
    // on the first line: Page Up is the chat's, Page Down the box's
    expect(chatMove("PageUp", mid, keys)).toBe("pageUp");
    expect(chatMove("PageDown", mid, keys)).toBe("");
    const last = { value: draft, start: 14, end: 14 };
    expect(chatMove("PageUp", last, keys)).toBe("");
    expect(chatMove("PageDown", last, keys)).toBe("pageDown");
  });

  it("takes the user's own keys for the previous and next message", () => {
    const own = { prev: "Alt+K", next: "Alt+J" };
    expect(chatMove("Alt+K", undefined, own)).toBe("prev");
    expect(chatMove("Alt+J", { value: "x", start: 1, end: 1 }, own)).toBe("next");
    expect(chatMove("Ctrl+ArrowUp", undefined, own)).toBe("");
    // a chord or no key is never one key's
    expect(chatMove("Escape", undefined, { prev: "Escape Escape", next: "" })).toBe("");
  });
});

describe("your previous and next message", () => {
  it("goes to the last one above the view's top and the first one below it", () => {
    const tops = [-2400, -900, 12, 600, 1500];
    expect(pickMessage(tops, -1)).toBe(1);
    expect(pickMessage(tops, 1)).toBe(3);
    // the one at the top already counts as there, either way
    expect(pickMessage([-900, 14, 900], -1)).toBe(0);
    expect(pickMessage([-900, 10, 900], 1)).toBe(2);
    // at the chat's top: the first message under its 20 px padding is there already
    expect(pickMessage([20, 700], 1)).toBe(1);
  });

  it("finds none before the first or after the last", () => {
    expect(pickMessage([12, 400], -1)).toBe(-1);
    expect(pickMessage([-500, 12], 1)).toBe(-1);
    expect(pickMessage([], 1)).toBe(-1);
  });
});
