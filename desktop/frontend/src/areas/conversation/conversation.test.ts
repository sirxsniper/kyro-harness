import { describe, expect, it } from "vitest";
import type { Item } from "../../lib/contract";
import { layout, turnLines } from "./blocks";
import { parseDiff, wordMarks } from "./diff";
import { renderMarkdown, stableEnd } from "./markdown";
import { commandLines, guideText, linesOf, messageParts, pasteTokens, splitThink, withoutAttached } from "./text";
import { thoughtShows } from "./thinking";

describe("guidance", () => {
  it("says guidance first, as the terminal does", () => {
    expect(guideText("unfinished task list items")).toBe("guidance · unfinished task list items");
    expect(guideText("guidance · keep the tests")).toBe("guidance · keep the tests");
    expect(guideText(undefined)).toBe("guidance");
  });
});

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
      it_("e1", "turn_end", { outcome: "done", tool_calls: 3 }),
      it_("p1", "permission", { title: "?" }),
    ]);
    expect(turns).toHaveLength(1);
    const b = turns[0].blocks;
    expect(b.map((x) => x.type)).toEqual(["user", "reply", "line", "reply"]);
    // the welcome went, the reads folded, the agent's step and the open prompt are not here
    expect(b[1].entries.map((e) => (e.type === "reads" ? "reads:" + e.items.length : e.item.id))).toEqual(["r1", "reads:2", "t3"]);
    expect(b[3].entries).toHaveLength(2);
    // the tile once per turn: the reply after the line goes on
    expect([b[1].cont, b[3].cont]).toEqual([false, true]);
  });

  it("draws a subagent as one row: its agent item takes the place of the call that started it", () => {
    const call = (id: string, task: string) => it_(id, "tool_call", { name: "agent", family: "agent", status: "running", input: { role: "explorer", task } });
    const turns = layout([
      it_("u1", "user_message", { text: "use helpers" }),
      call("t1", "Push the branch."),
      call("t2", "Read the docs."),
      it_("run1", "agent", { role: "explorer", title: "agent 1", task: "Read the docs.", state: "running" }),
      it_("u2", "user_message", { text: "again" }),
      call("t3", "Push it again."),
    ]);
    const ids = turns.map((t) => t.blocks.flatMap((b) => b.entries.map((e) => (e.type === "item" ? e.item.id : e.id))));
    // t2 started run1 (the same task): it goes; t1's agent has not come yet; t3 is another turn's
    expect(ids).toEqual([["u1", "t1", "run1"], ["u2", "t3"]]);
  });

  it("shows a call that asked after what it showed, its answer under its row, and the workflow's echo of its row not at all", () => {
    const turns = layout([
      it_("u1", "user_message", { text: "/plan" }),
      it_("t1", "tool_call", { name: "workflow", status: "done", input: { action: "checks" }, display: "checks changed" }),
      it_("d1", "document", { title: "CHECKS" }),
      it_("q1", "question", { header: "Checks", resolved: { by: "remote", option_id: "o0" } }),
      it_("w1", "workflow_phase", { text: "checks changed" }),
      it_("w2", "workflow_phase", { text: "build → critique" }),
      it_("a1", "assistant_message", { text: "On it.", done: true }),
    ]);
    const ids = turns[0].blocks.flatMap((b) => b.entries.map((e) => (e.type === "item" ? e.item.id : e.id)));
    expect(ids).toEqual(["u1", "d1", "t1", "q1", "w2", "a1"]);
    // the answer stands under the call in its run of rows, as a permission's does
    const call = turns[0].blocks.find((b) => b.entries.some((e) => e.type === "item" && e.item.id === "t1"))!;
    expect(call.type).toBe("reply");
    expect(call.entries.map((e) => (e.type === "item" ? e.item.id : e.id)).slice(0, 2)).toEqual(["t1", "q1"]);
  });

  it("puts an ask_user answer under the row that asked, not above it", () => {
    const turns = layout([
      it_("u1", "user_message", { text: "ask me" }),
      it_("t1", "tool_call", { name: "ask_user", status: "done", display: "→ Red" }),
      it_("q1", "question", { header: "Colour", resolved: { by: "remote", option_id: "o0" } }),
      it_("a1", "assistant_message", { text: "Red it is.", done: true }),
    ]);
    expect(turns[0].blocks.map((b) => b.type)).toEqual(["user", "reply"]);
    expect(turns[0].blocks[1].entries.map((e) => (e.type === "item" ? e.item.id : e.id))).toEqual(["t1", "q1", "a1"]);
  });

  it("leaves out a picker the user closed, and keeps a question Kyro asked that was skipped", () => {
    const turns = layout([
      it_("u1", "user_message", { text: "hi" }),
      it_("p1", "picker", { title: "Bench: pick a test", resolved: { by: "remote", dismissed: true } }),
      it_("q1", "question", { text: "Which?", resolved: { by: "remote", dismissed: true } }),
      it_("p2", "picker", { title: "Model", resolved: { by: "remote", option_id: "m1" } }),
    ]);
    expect(turns[0].blocks.map((b) => b.key)).toEqual(["u1", "q1", "p2"]);
  });

  it("opens an empty session on the welcome", () => {
    expect(layout([])[0].blocks[0].entries[0]).toMatchObject({ type: "item", item: { kind: "welcome" } });
    expect(layout([it_("h1", "history", { turns: [] })])[0].blocks[0].entries[0]).toMatchObject({ item: { kind: "history" } });
  });

  it("leaves out the notice of secrets kept out of a message (the message says it)", () => {
    const turns = layout([it_("u1", "user_message", { text: "pw $KYRO_SECRET_1" }), it_("n1", "notice", { tag: "secrets", text: "1 password kept out of the chat as $KYRO_SECRET_1: …" }), it_("n2", "notice", { text: "other" })]);
    expect(turns.flatMap((t) => t.blocks.map((b) => b.key))).toEqual(["u1", "n2"]);
  });

  it("keeps the welcome off a conversation compacted into its summary", () => {
    const turns = layout([it_("w1", "welcome"), it_("c1", "compacted", { summary: "s" })]);
    expect(turns.flatMap((t) => t.blocks.flatMap((b) => b.entries.map((e) => (e.type === "item" ? e.item.kind : e.type))))).toEqual(["compacted"]);
  });

  it("shows a message sent after the turn once, a refusal by its notice, no footer for a turn that only talked", () => {
    const turns = layout([
      it_("u1", "user_message", { text: "first" }),
      it_("u2", "user_message", { text: "later", note: "· after this turn" }),
      it_("e1", "turn_end", { outcome: "done", tool_calls: 0, checks: "none" }),
      it_("u3", "user_message", { text: "later" }),
      it_("a1", "assistant_message", { refusal: "The model declined to answer: no.", done: true }),
      it_("n1", "notice", { text: "The model declined to answer: no.", level: "warn" }),
    ]);
    expect(turns.map((t) => t.key)).toEqual(["u1", "u3"]);
    expect(turns[0].blocks.map((b) => b.type)).toEqual(["user"]);
    expect(turns[1].blocks.map((b) => b.type)).toEqual(["user", "line"]);
  });

  it("has no footer for a turn stopped before it changed or checked anything; one that changed a file keeps it", () => {
    const quiet = layout([
      it_("u1", "user_message", { text: "go" }),
      it_("a1", "assistant_message", { text: "Slowly", done: true }),
      it_("e1", "turn_end", { outcome: "stopped", tool_calls: 2, checks: "none" }),
      it_("n1", "notice", { text: "Stopped. Tell Kyro what to do differently.", level: "warn", tag: "stopped" }),
    ]);
    expect(quiet[0].blocks.flatMap((b) => b.entries.map((e) => (e.type === "item" ? e.item.id : e.type)))).toEqual(["u1", "a1", "n1"]);
    const changed = layout([it_("u1", "user_message", { text: "go" }), it_("e1", "turn_end", { outcome: "stopped", tool_calls: 1, checks: "none", changed: [{ path: "a.txt", added: 1, removed: 0 }] })]);
    expect(changed[0].blocks[1].entries[0]).toMatchObject({ item: { id: "e1" } });
  });

  it("leaves out an answered box another area drew", () => {
    const items = [it_("u1", "user_message", { text: "x" }), it_("p1", "picker", { title: "Settings", resolved: { dismissed: true } })];
    expect(layout(items, (id) => id === "p1")[0].blocks).toHaveLength(1);
  });

  it("leaves no line for a picker closed without a choice", () => {
    const turns = layout([it_("u1", "user_message", { text: "x" }), it_("p1", "picker", { title: "Rewind", resolved: { by: "terminal", dismissed: true } })]);
    expect(turns[0].blocks).toHaveLength(1);
  });

  it("keeps an answered prompt as a line", () => {
    const turns = layout([it_("u1", "user_message", { text: "x" }), it_("p1", "question", { text: "?", resolved: { by: "terminal" } })]);
    expect(turns[0].blocks[1].type).toBe("line");
  });

  it("leaves out the row of the call a permission card waits on, until it is answered", () => {
    const call = it_("t1", "tool_call", { name: "write_file", status: "writing", size: 12 });
    const waiting = layout([it_("u1", "user_message", { text: "x" }), call, it_("p1", "permission", { tool: "write_file" })]);
    expect(waiting[0].blocks).toHaveLength(1);
    const answered = layout([it_("u1", "user_message", { text: "x" }), { ...call, fields: { ...call.fields, status: "denied" } }, it_("p1", "permission", { tool: "write_file", resolved: { by: "remote", option_id: "no" } })]);
    expect(answered[0].blocks[1].entries[0]).toMatchObject({ item: { id: "t1" } });
  });

  it("keeps an answered permission card's line under its call, in the reply's run of rows", () => {
    const turns = layout([
      it_("u1", "user_message", { text: "x" }),
      it_("t1", "tool_call", { name: "write_file", status: "done" }),
      it_("p1", "permission", { tool: "write_file", resolved: { by: "terminal", option_id: "once" } }),
      it_("r1", "reasoning", { text: "next", done: true }),
      it_("t2", "tool_call", { name: "run_shell_command", status: "done" }),
    ]);
    const b = turns[0].blocks;
    expect(b.map((x) => x.type)).toEqual(["user", "reply"]);
    expect(b[1].entries.map((e) => (e.type === "item" ? e.item.id : e.id))).toEqual(["t1", "p1", "r1", "t2"]);
  });

  it("leaves out the running call that asks a question while its card waits (a plan's document stays)", () => {
    const call = it_("t1", "tool_call", { name: "approve_plan", status: "running" });
    const doc = it_("d1", "document", { header: "Plan", text: "# Plan" });
    const waiting = layout([it_("u1", "user_message", { text: "x" }), call, doc, it_("p1", "question", { header: "Plan", text: "Approve?" })]);
    expect(waiting[0].blocks.flatMap((b) => b.entries).map((e) => (e.type === "item" ? e.item.id : e.id))).toEqual(["u1", "d1"]);
    const other = layout([it_("u1", "user_message", { text: "x" }), it_("t2", "tool_call", { name: "run_shell_command", status: "running" }), it_("p2", "question", { text: "?" })]);
    expect(other[0].blocks[1].entries[0]).toMatchObject({ item: { id: "t2" } });
  });

  it("shows a subagent, a background job and the task list once: as their own rows, not their calls' too", () => {
    const ids = (items: Item[]) => layout(items).flatMap((t) => t.blocks.flatMap((b) => b.entries)).map((e) => (e.type === "item" ? e.item.id : e.id));
    expect(
      ids([
        it_("u1", "user_message", { text: "x" }),
        it_("t1", "tool_call", { name: "agent", status: "done", display: "explorer · agent 1 · 1 line" }),
        it_("run1", "agent", { title: "agent 1", role: "explorer", state: "finished", view: "work" }),
        it_("t2", "tool_call", { name: "run_shell_command", status: "running", display: "background job 2 · running" }),
        it_("job2", "job", { label: "node tick.js", command: "node tick.js", state: "running", view: "work" }),
        it_("t3", "tool_call", { name: "todo_write", status: "done", display: "1 of 3 done" }),
        it_("td1", "todo", { items: [] }),
        // a call that failed keeps its row
        it_("t4", "tool_call", { name: "agent", status: "error", display: "agent 9 · failed" }),
        // the workflow call's display said again
        it_("t5", "tool_call", { name: "workflow", status: "done", display: "build → critique" }),
        it_("wp1", "workflow_phase", { text: "build → critique" }),
      ]),
    ).toEqual(["u1", "run1", "job2", "td1", "t4", "t5"]);
  });
});

describe("thoughts", () => {
  it("shows a thought by Show thinking: Hidden never, Full open, Collapsed from 10 s or when opened", () => {
    expect(thoughtShows("hidden", "x", true, 20_000, true)).toBe(false);
    expect(thoughtShows("full", "x", true, undefined, undefined)).toBe(true);
    expect(thoughtShows("full", "x", true, undefined, false)).toBe(false);
    expect(thoughtShows("collapsed", "x", true, 2_000, undefined)).toBe(false);
    expect(thoughtShows("collapsed", "x", true, 12_000, undefined)).toBe(true);
    expect(thoughtShows("collapsed", "x", true, 2_000, true)).toBe(true);
    expect(thoughtShows("collapsed", "x", false, undefined, false)).toBe(true);
    expect(thoughtShows("full", "  \n", true, undefined, undefined)).toBe(false);
  });
});

describe("output lines", () => {
  it("counts no line for a trailing newline", () => {
    expect(linesOf("5\n")).toEqual(["5"]);
    expect(linesOf("a\n\nb")).toEqual(["a", "", "b"]);
    expect(linesOf("")).toEqual([]);
  });

  it("keeps a command's output lines only, as the terminal's preview does", () => {
    const ok = "exit_code: 0\nstdout:\n5\n";
    expect(commandLines(ok, false)).toEqual(["5"]);
    const bad = "exit_code: 3\nstdout:\nboom\nstderr:\nno such file\nThe command failed. Read the error above and fix its cause before running it again; do not repeat it unchanged.\n";
    expect(commandLines(bad, true)).toEqual(["boom", "no such file"]);
    expect(commandLines("exit_code: 124\nThe command timed out after 2m0s.\n", true)).toEqual([]);
  });
});

describe("your message", () => {
  it("draws a paste token as the paste chip, inline code and secrets as chips", () => {
    expect(messageParts("see [pasted text 1 · 60 lines · 889 B] and `x`")).toEqual([
      { t: "see " },
      { t: "Pasted text 1 · 60 lines · 889 B", paste: true },
      { t: " and " },
      { t: "x", code: true },
    ]);
    expect(pasteTokens("[pasted text 1 · 1 line · 12 B]\n[pasted text 2 · 3,000 lines · 260 KB]")).toBe(2);
    // an @mention at a word's start is the box's file chip; an address is no mention
    expect(messageParts('fix @src/a.ts and @"my notes.md" for me@example.com')).toEqual([
      { t: "fix " },
      { t: "@src/a.ts", at: true },
      { t: " and " },
      { t: '@"my notes.md"', at: true },
      { t: " for me@example.com" },
    ]);
  });

  it("leaves out the @path the engine added for a file the window handed over, keeping the user's words", () => {
    const text = "what is in this picture\n@C:\\Users\\me\\home\\tmp\\desktop-attach\\e6c7\\red-square.png";
    expect(withoutAttached(text, ["red-square.png"])).toBe("what is in this picture");
    expect(withoutAttached('look @"D:/my files/a b.png" now', ["a b.png"])).toBe("look now");
    // a file mentioned by the user that is not an attachment stays
    expect(withoutAttached("fix @src/app.ts please", ["red-square.png"])).toBe("fix @src/app.ts please");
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

describe("a turn's height before it is drawn", () => {
  it("grows with what the turn holds, not one size for all", () => {
    const short = layout([it_("u1", "user_message", { text: "hi" }), it_("a1", "assistant_message", { text: "Hello.", done: true })]);
    const long = layout([
      it_("u1", "user_message", { text: "build it" }),
      ...Array.from({ length: 40 }, (_, i) => it_("t" + i, "tool_call", { family: "shell", status: "done", name: "shell" })),
      it_("a1", "assistant_message", { text: "Done.\n\n" + "A sentence of about sixty characters, written out in full.\n".repeat(30), done: true }),
      it_("e1", "turn_end", { outcome: "done", tool_calls: 40, checks: "passed" }),
    ]);
    const a = turnLines(short[0]);
    const b = turnLines(long[0]);
    // about 4 lines (88 px) for a greeting, about 100 lines (2,200 px) for 40 calls and a long reply
    expect(a).toBeGreaterThan(3);
    expect(a).toBeLessThan(8);
    expect(b).toBeGreaterThan(80);
    expect(b).toBeLessThan(140);
  });

  it("counts a long message as the bubble folds it and a code block by its lines", () => {
    const msg = layout([it_("u1", "user_message", { text: "line\n".repeat(200) })]);
    expect(turnLines(msg[0])).toBeLessThan(14);
    const code = layout([it_("u1", "user_message", { text: "x" }), it_("a1", "assistant_message", { text: "```go\n" + "fmt.Println(1)\n".repeat(20) + "```", done: true })]);
    expect(turnLines(code[0])).toBeGreaterThan(18);
  });

  it("counts a reopened conversation by its exchanges", () => {
    const turns = layout([
      it_("h1", "history", {
        turns: Array.from({ length: 10 }, () => ({ user: "please do it", replies: ["Done:\n- one\n- two"], tools: 3 })),
      }),
    ]);
    expect(turnLines(turns[0])).toBeGreaterThan(50);
  });
});
