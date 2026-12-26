import { describe, expect, it } from "vitest";
import { apply, emptyTranscript, openPrompt } from "./reduce";

describe("the session protocol's events", () => {
  it("builds a streamed reply and keeps the state", () => {
    const t = emptyTranscript();
    apply(t, { type: "snapshot", reason: "start", omitted: 0, items: [{ id: "w1", kind: "welcome", fields: { mode: "ask" } }], state: { input: {} } });
    apply(t, { type: "item_add", id: "a2", kind: "assistant_message", fields: { text: "", done: false } });
    apply(t, { type: "item_append", id: "a2", field: "text", text: "Hello" });
    apply(t, { type: "item_append", id: "a2", field: "text", text: " world" });
    apply(t, { type: "item_update", id: "a2", fields: { done: true } });
    apply(t, { type: "state", input: { suggestion: "go on" } });
    expect(t.items.map((x) => x.id)).toEqual(["w1", "a2"]);
    expect(t.items[1].fields).toEqual({ text: "Hello world", done: true });
    expect(t.state.input).toEqual({ suggestion: "go on" });
  });

  it("removes a field on null and an item with its children", () => {
    const t = emptyTranscript();
    apply(t, { type: "item_add", id: "run1", kind: "agent", fields: { title: "agent 1" } });
    apply(t, { type: "item_add", id: "t.c1", kind: "tool_call", parent: "run1", fields: { name: "read_file", size: 12 } });
    apply(t, { type: "item_update", id: "t.c1", fields: { size: null, status: "done" } });
    expect(t.items[1].fields).toEqual({ name: "read_file", status: "done" });
    apply(t, { type: "item_remove", id: "run1" });
    expect(t.items).toEqual([]);
  });

  it("truncates from a top-level item (a rewind)", () => {
    const t = emptyTranscript();
    for (const id of ["u1", "a2", "u3", "a4"]) apply(t, { type: "item_add", id, kind: "notice", fields: { text: id, level: "info" } });
    apply(t, { type: "item_add", id: "c5", kind: "tool_call", parent: "a4", fields: {} });
    apply(t, { type: "item_truncate", id: "u3" });
    expect(t.items.map((x) => x.id)).toEqual(["u1", "a2"]);
  });

  it("finds the open prompt and returns command results", () => {
    const t = emptyTranscript();
    apply(t, { type: "item_add", id: "p1", kind: "picker", fields: { title: "Settings", options: [] } });
    expect(openPrompt(t)?.id).toBe("p1");
    apply(t, { type: "item_update", id: "p1", fields: { resolved: { by: "remote", option_id: "i0" } } });
    expect(openPrompt(t)).toBeUndefined();
    const ack = apply(t, { type: "command_ack", command_id: "d1", status: "accepted", what: "ran" });
    expect(ack?.command_id).toBe("d1");
  });
});
