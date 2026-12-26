import { describe, expect, it } from "vitest";
import type { Item } from "../../lib/contract";
import { layout } from "./blocks";
import { parseDiff, wordMarks } from "./diff";
import { renderMarkdown, stableEnd } from "./markdown";
import { splitThink } from "./text";

const it_ = (id: string, kind: string, fields: Record<string, unknown> = {}, parent?: string) => ({ id, kind, fields, parent }) as unknown as Item;

describe("layout", () => {
  it("makes turns of your message, Kyro's reply block and lines", () => {
    const turns = layout([
      it_("w1", "welcome", { mode: "ask" }),
      it_("u1", "user_message", { text: "hi" }),
      it_("r1", "reasoning", { text: "…", done: true }),
      it_("t1", "tool_call", { family: "read", status: "done" }),
      it_("t2", "tool_call", { family: "read", status: "done" }),
      it_("t3", "tool_call", { family: "edit", status: "done", diff: "+1 a" }),
      it_("s1", "tool_call", { family: "read", status: "done" }, "agent1"),
      it_("n1", "notice", { text: "Goal · turn 2", level: "info", tag: "goal" }),
      it_("a1", "assistant_message", { text: "done", done: true }),
      it_("e1", "turn_end", { outcome: "done" }),
      it_("p1", "permission", { title: "?" }),
    ]);
    expect(turns).toHaveLength(1);
    const b = turns[0].blocks;
    expect(b.map((x) => x.type)).toEqual(["user", "reply", "line", "reply"]);
    // the welcome went, the reads folded, the agent's step and the open prompt are not here
    expect(b[1].entries.map((e) => (e.type === "reads" ? "reads:" + e.items.length : e.item.id))).toEqual(["r1", "reads:2", "t3"]);
    expect(b[3].entries).toHaveLength(2);
  });

  it("keeps an answered prompt as a line", () => {
    const turns = layout([it_("u1", "user_message", { text: "x" }), it_("p1", "question", { text: "?", resolved: { by: "terminal" } })]);
    expect(turns[0].blocks[1].type).toBe("line");
  });
});

describe("diffs", () => {
  it("reads the numbered form, gaps and the cut", () => {
    const d = parseDiff(" 14 .a { padding: 1px; }\n-15 .b { color: #fff; }\n+15 .b { color: var(--text); }\n … \n+40 new\n … 3 more changed lines");
    expect(d.map((l) => l.kind)).toEqual(["ctx", "del", "add", "gap", "add", "more"]);
    expect(d[1].num).toBe(15);
    expect(d[1].text).toBe(".b { color: #fff; }");
    expect(d[1].marks).toBeTruthy();
    expect(d[2].text.slice(...d[2].marks![0])).toContain("var");
  });

  it("marks only the words that changed", () => {
    const [a, b] = wordMarks("background: #fff; color: #1f2328;", "background: var(--surface); color: var(--text);");
    expect(a).toBeTruthy();
    expect(b).toBeTruthy();
    expect(wordMarks("totally different", "nothing alike here")).toEqual([undefined, undefined]);
  });
});

describe("markdown", () => {
  it("never renders raw HTML and keeps only safe links", () => {
    const { html } = renderMarkdown('<script>alert(1)</script>\n\n[x](javascript:alert(1)) [y](https://e.com) <img src=x onerror=1>');
    expect(html).not.toContain("<script");
    expect(html).not.toContain("<img");
    expect(html).not.toContain("javascript:");
    expect(html).toContain('data-href="https://e.com"');
  });

  it("numbers code blocks from the start it is given", () => {
    const { html, codes } = renderMarkdown("```js\na()\n```\n\n```\nb\n```", 2);
    expect(codes).toBe(2);
    expect(html).toContain('data-copy="3"');
    expect(html).toContain('data-copy="4"');
  });

  it("finds where a streamed text is finished", () => {
    expect(stableEnd("one\n\ntwo")).toBe(5);
    expect(stableEnd("one\n\n```\ncode\n\nmore")).toBe(5);
    expect(stableEnd("```\ncode\n```\nafter")).toBe(13);
  });

  it("splits a leading <think> block", () => {
    expect(splitThink("<think>hmm</think>\n\nAnswer")).toEqual({ think: "hmm", closed: true, reply: "Answer" });
    expect(splitThink("<think>still")).toEqual({ think: "still", closed: false, reply: "" });
    expect(splitThink("plain")).toEqual({ closed: true, reply: "plain" });
  });
});
