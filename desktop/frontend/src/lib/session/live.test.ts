import { describe, expect, it } from "vitest";
import type { Item } from "../contract";
import { thinksNow } from "./live";

const it_ = (id: string, kind: string, fields: Record<string, unknown> = {}, parent?: string) => ({ id, kind, fields, parent }) as unknown as Item;

describe("what a turn does now", () => {
  it("thinks while a thought streams, also one inside the reply's <think> block", () => {
    expect(thinksNow([it_("u", "user_message"), it_("r", "reasoning", { text: "hmm", done: false })])).toBe(true);
    expect(thinksNow([it_("r", "reasoning", { text: "hmm", done: true }), it_("a", "assistant_message", { text: "Hi", done: false })])).toBe(false);
    expect(thinksNow([it_("a", "assistant_message", { text: "<think>hmm", done: false })])).toBe(true);
    expect(thinksNow([it_("a", "assistant_message", { text: "<think>hmm</think>Hi", done: false })])).toBe(false);
    expect(thinksNow([it_("r", "reasoning", { done: false }), it_("t", "tool_call", { status: "running" })])).toBe(false);
    // an agent's own items do not count
    expect(thinksNow([it_("r", "reasoning", { done: false }, "agent1")])).toBe(false);
  });
});
