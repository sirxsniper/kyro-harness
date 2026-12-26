// Scenarios of the conversation: a normal turn (reasoning, a read, an edit
// with its diff, a streamed reply, the turn's end), the prompts, and a
// gallery with one item of every kind. Send "gallery", "permission",
// "question", "picker" or "field" in a mock session to see them.

import type { Scenario } from "../core";

const reply = `I'll add light and dark theme tokens, a toggle on the settings page, and save the choice on the member's profile. Then I'll run the tests and picture the page at both widths.

\`\`\`css
[data-theme="dark"] { --surface: #12161c; --text: #e6edf3; }
\`\`\`

Done: the toggle is under **Appearance**, and the choice is kept per user.`;

const diff = ` 14  .settings { padding: 24px; }
-15  .settings { background: #fff; color: #1f2328; }
+15  .settings { background: var(--surface); color: var(--text); }
+16  [data-theme="dark"] { --surface: #12161c; --text: #e6edf3; }`;

export const conversation: Scenario = async ({ core, cmd }) => {
  if (cmd.type !== "send_message") return false;
  const text = cmd.text.trim();
  const word = text.toLowerCase();
  if (["gallery", "permission", "question", "picker", "field"].includes(word)) return false;
  core.ack(cmd, { status: "accepted", what: "started" });
  await core.runTurn(text, async () => {
    const r = core.add("reasoning", { text: "", done: false });
    await core.stream(r, "text", "The settings page has its own stylesheet; the tokens go there, the toggle in settings.js.", 20);
    core.update(r, { done: true, took_ms: 1800 });
    const read = core.add("tool_call", { name: "read_file", label: "Read", icon: "◇", family: "read", status: "running", summary: "web/settings.css", started_at: Date.now() });
    await core.wait(250);
    core.update(read, { status: "done", display: "86 lines", result: ".settings { padding: 24px; }\n…", duration_ms: 12, path: "web/settings.css" });
    const edit = core.add("tool_call", { name: "edit", label: "Edit", icon: "✎", family: "edit", status: "writing", size: 0, summary: "web/settings.css" });
    for (let s = 200; s <= 1200; s += 250) {
      core.update(edit, { size: s });
      await core.wait(60);
    }
    core.update(edit, { status: "running", started_at: Date.now(), size: null });
    await core.wait(200);
    core.update(edit, { status: "done", display: "+42 −6", diff, diff_format: "numbered", added: 42, removed: 6, path: "web/settings.css", duration_ms: 31 });
    const a = core.add("assistant_message", { text: "", done: false });
    core.status({ activity: "writing 318.4 tok/s", live_tps: 318.4 });
    await core.stream(a, "text", reply, 25);
    core.update(a, { done: true });
  });
  return true;
};

export const prompts: Scenario = async ({ core, cmd }) => {
  if (cmd.type === "send_message") {
    const word = cmd.text.trim().toLowerCase();
    if (!["permission", "question", "picker", "field"].includes(word)) return false;
    core.ack(cmd, { status: "accepted", what: "started" });
    core.status({ state: "waiting" });
    switch (word) {
      case "permission":
        core.add("permission", {
          title: "Change this file?", tool: "edit", summary: "web/settings.css", category: "write",
          reason: "Ask mode asks before every edit.", remember: "edits in this project",
          preview: { path: "web/settings.css", added: 2, removed: 1, new_file: false, diff_format: "numbered", diff },
          options: [
            { id: "once", label: "Yes, change it", style: "primary" },
            { id: "always", label: "Yes, and don't ask again for edits in this project" },
            { id: "no", label: "No, and tell Kyro what to do instead", style: "danger", with_text: true },
          ],
        });
        break;
      case "question":
        core.add("question", {
          header: "Plan", text: "Approve this plan (.kyro/plans/dark-mode.md)?", allow_text: true, text_max: 4000,
          text_label: "Change it", placeholder: "say what to change",
          options: [
            { id: "o0", label: "Build it with a workflow", description: "build, critique, review, fix, final checks", recommended: true },
            { id: "o1", label: "Build it now", description: "no workflow; small work" },
            { id: "o2", label: "Keep it for later", description: "approved as it is; /build builds it" },
          ],
        });
        break;
      case "picker":
        core.add("picker", {
          title: "Choose a model", filter: true, selected: "i0",
          options: [
            { id: "i0", label: "Flash-Next", description: "256K · tools · ● loaded", group: "Kyro", current: true },
            { id: "i1", label: "Nova", description: "1M · tools · vision", group: "Kyro" },
            { id: "i2", label: "gpt-5.5", description: "400K · tools · vision", group: "OpenAI" },
          ],
          actions: [{ id: "v", label: "Use as the vision model" }, { id: "s", label: "Use for subagents" }],
        });
        break;
      case "field":
        core.add("field", { label: "API key for OpenAI", hint: "kept in Windows' Credential Manager", mask: true, text_max: 4096 });
        break;
    }
    return true;
  }
  if (cmd.type === "answer") {
    const it = core.item(cmd.request_id);
    if (!it || (it.fields as { resolved?: unknown }).resolved) {
      core.ack(cmd, { status: "refused", what: "refused", message: "No prompt waits with that id: it was answered or closed." });
      return true;
    }
    core.update(cmd.request_id, {
      resolved: cmd.dismiss
        ? { by: "remote", command_id: cmd.id, dismissed: true }
        : { by: "remote", command_id: cmd.id, option_id: cmd.option_id, action: cmd.action, text: cmd.text },
    });
    core.ack(cmd, { status: "accepted", what: "answered" });
    core.status({ state: "idle" });
    return true;
  }
  return false;
};

export const gallery: Scenario = async ({ core, cmd }) => {
  if (cmd.type !== "send_message" || cmd.text.trim().toLowerCase() !== "gallery") return false;
  core.ack(cmd, { status: "accepted", what: "started" });
  await core.runTurn("gallery", async () => {
    core.add("history", { turns: [{ user: "Fix the login redirect", replies: ["Fixed: the redirect keeps the page."], tools: 7 }], earlier: 3 });
    core.add("notice", { text: "Connected to Kyro · Flash-Next.", level: "ok" });
    core.add("notice", { text: "Weekly limit: 92% used · resets Mon 09:00", level: "limit", tag: "weekly_limit" });
    core.add("guide", { label: "guidance · keep the tests", guide: "tests", note: "Run the project's tests with verify." });
    core.add("todo", { items: [
      { text: "Read the settings page and its styles", status: "completed" },
      { text: "Add light and dark theme tokens", status: "completed" },
      { text: "Save the toggle on the member's profile", status: "in_progress", started_at: Date.now() - 62000 },
      { text: "Test and picture the page running", status: "pending" },
    ] });
    core.add("tool_call", { name: "run_shell_command", label: "Shell", icon: "$", family: "command", status: "error", summary: "npm test", display: "exit 1", exit_code: 1, reason: "exit 1\n2 tests failed", result: "FAIL tests/settings.test.js\n  ✕ keeps the theme (12 ms)", flags: ["delete"], duration_ms: 3200 });
    core.add("tool_call", { name: "screenshot", label: "Screenshot", icon: "▣", family: "other", status: "done", summary: "localhost:8123/settings", display: "1280×800", link: "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop\\tmp\\shot-1.png" });
    core.add("command_output", { text: "Context: 97K of 256K\n  system 12K · tools 9K · conversation 76K" });
    core.add("workflow", { state: "running", phases: [
      { name: "build", state: "done", took_ms: 161000 },
      { name: "critique", state: "running", started_at: Date.now() - 30000 },
      { name: "review", state: "todo" }, { name: "fix", state: "todo" }, { name: "final_checks", state: "todo" },
    ] });
    core.add("workflow_phase", { text: "critique: 3 proposals" });
    core.add("agent", { role: "critic", title: "agent 2", task: "Critique the dark mode change", state: "running", view: "work", started_at: Date.now() - 30000, background: true, activity: "Reading web/settings.js", tool_calls: 6 });
    core.add("job", { view: "work", state: "running", started_at: Date.now() - 250000, label: "port 8123", command: "php -S localhost:8123", pid: 31337, log: "job-1.log", tail: ["[Fri Dec 26 01:44:02] GET /settings 200"] });
    core.add("goal", { card: "met", text: "The settings page has a working dark mode", status: "met", turns: 4 });
    core.add("compacted", { title: "Conversation compacted", figures: "182K → 21K tokens", summary: "## Summary\nThe user asked for a dark mode…", request: "" });
    const a = core.add("assistant_message", { text: "", done: false });
    await core.stream(a, "text", "That is one of every item kind.", 20);
    core.update(a, { done: true });
  });
  return true;
};
