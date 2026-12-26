// Mock data for the panel: a session at work as the Work, Changes, Pictures
// and Session tabs and the views draw it (a goal, a workflow with agents and
// their steps, a task list, background jobs, pictures with their reviews,
// changed files). Used by the panel's harness page and its browser checks;
// the mock backend can run it as a scenario (send "work" in a mock session)
// when its panel.ts lists panelWorkScenario.

import type { Scenario } from "../../../lib/backend/mock/core";
import type { MockCore } from "../../../lib/backend/mock/core";

/** Fills a mock session with work in progress. */
export function fillWork(core: MockCore, working = true): void {
  const now = Date.now();
  core.add("user_message", { text: "Add a dark mode toggle to the settings page and remember it per user.", from: "terminal", turn: 1 });
  core.add("user_message", { text: "Build the jobs panel from the plan, with a workflow.", from: "terminal", turn: 2 });
  core.add("todo", {
    items: [
      { text: "Read the settings page and its styles", status: "completed", started_at: now - 221_000 },
      { text: "Add light and dark theme tokens", status: "completed", started_at: now - 203_000 },
      { text: "Save the toggle on the member's profile", status: "in_progress", started_at: now - 62_000 },
      { text: "Test and picture the page", status: "pending" },
    ],
  });
  core.add("workflow", {
    view: "work",
    goal: "Build the jobs panel",
    state: "running",
    phase: "review",
    started_at: now - 872_000,
    plan_file: ".kyro/plans/jobs-panel.md",
    checks: ["go vet ./...", "go test ./..."],
    phases: [
      { name: "build", state: "done", started_at: now - 872_000, ended_at: now - 387_000, took_ms: 485_000, result: "the panel lists jobs with their ports; 12 tests added" },
      { name: "critique", state: "done", started_at: now - 387_000, ended_at: now - 227_000, took_ms: 160_000, result: "4 proposals" },
      { name: "review", state: "running", started_at: now - 227_000 },
      { name: "fix", state: "todo" },
      { name: "final_checks", state: "todo" },
    ],
  });
  const a1 = "run1";
  core.events({ type: "item_add", id: a1, kind: "agent", fields: { role: "builder", title: "agent 1", task: "Build the jobs panel from .kyro/plans/jobs-panel.md: the list, the port column, the Stop button, and tests.", state: "finished", view: "work", started_at: now - 870_000, ended_at: now - 385_000, phase: "build", background: true, tool_calls: 14, report: "Built the panel: it lists jobs with their ports and a Stop button.\n\n- 12 tests added in jobs_test.go\n- the port column is 8 characters wide", files: [{ path: "internal/tui/jobs.go", added: 120, removed: 4 }] } });
  core.events({ type: "item_add", id: "run2", kind: "agent", fields: { role: "critic", title: "agent 2", task: "Critique the jobs panel.", state: "finished", view: "work", started_at: now - 385_000, ended_at: now - 228_000, phase: "critique", background: true, tool_calls: 6, report: "4 proposals: stop button focus, port column width, empty state, a race on reload." } });
  core.events({ type: "item_add", id: "run3", kind: "agent", fields: { role: "reviewer", title: "agent 3", task: "Judge the critic's 4 proposals against the code, find defects of your own, and run the checks.", state: "running", view: "work", started_at: now - 227_000, phase: "review", background: true, activity: "Judging proposal 4 · running go test ./... as job 2", tool_calls: 9, words: "The race on reload is real: the list is read before the jobs table is ready." } });
  core.events({ type: "item_add", id: "t.c90", kind: "tool_call", parent: "run3", fields: { name: "read_file", label: "Read", icon: "◇", family: "read", status: "done", summary: "4 files", display: "internal/tui/jobs.go, jobs_test.go…", duration_ms: 300 } });
  core.events({ type: "item_add", id: "t.c91", kind: "tool_call", parent: "run3", fields: { name: "grep_search", label: "Search", icon: "◇", family: "search", status: "done", summary: "data-theme", display: "6 matches", duration_ms: 200 } });
  core.events({ type: "item_add", id: "t.c92", kind: "tool_call", parent: "run3", fields: { name: "edit", label: "Edit", icon: "✎", family: "edit", status: "done", summary: "tests/e2e/helpers.ts", added: 14, removed: 2, diff: " … \n 10 export function open() {\n-11   return page.goto('/settings');\n+11   return page.goto('/settings?theme=dark');\n 12 }", diff_format: "numbered", duration_ms: 100 } });
  core.events({ type: "item_add", id: "t.c93", kind: "tool_call", parent: "run3", fields: { name: "run_shell_command", label: "Shell", icon: "$", family: "command", status: "done", summary: "go test ./...", display: "Started background job: job 2", duration_ms: 400 } });
  core.events({ type: "item_add", id: "t.c94", kind: "tool_call", parent: "run3", fields: { name: "verify", label: "Checks", icon: "✓", family: "other", status: "error", summary: "npm test", display: "1 failing", reason: "npm test (2.3s)\nexpected theme 'dark' after reload, got 'light'", result: "✗ npm test (2.3s)\n  expected theme 'dark' after reload, got 'light'\n  at tests/settings.test.js:41\n✓ 17 passed", flags: ["delete"], duration_ms: 2300 } });
  core.events({ type: "item_add", id: "job1", kind: "job", fields: { view: "work", state: "running", started_at: now - 250_000, label: "port 8123", command: "php -S localhost:8123", pid: 31337, log: "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop\\logs\\job-1.log", tail: ["[Fri Dec 26 01:44:02] 127.0.0.1 GET /settings 200", "[Fri Dec 26 01:44:09] 127.0.0.1 GET /settings.css 200"] } });
  core.events({ type: "item_add", id: "job2", kind: "job", fields: { view: "work", state: "running", started_at: now - 41_000, label: "go test", command: "go test ./...", pid: 9120, log: "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop\\logs\\job-2.log", tail: ["> kyro-console@1.4.0 e2e", "Running 6 tests using 2 workers", "  ✓ 1 toggle switches the theme (1.2s)", "  ✗ 3 the choice survives a reload (2.1s)", "  ✓ 4 text stays readable in dark (0.9s)"] } });
  core.events({ type: "item_add", id: "job3", kind: "job", fields: { view: "work", state: "exited", started_at: now - 130_000, ended_at: now - 3_000, label: "npm test", command: "npm test", pid: 4410, log: "job-3.log", exit_code: 1, tail: ["1 failing"] } });
  core.add("turn_end", {
    outcome: "done",
    checks: "unchecked",
    tool_calls: 11,
    duration_ms: 178_000,
    evidence: ["npm test passed", "not pictured yet: /login"],
    changed: [{ path: "src/results.css", added: 18, removed: 4, binary: false }],
  });
  const status = { ...core.state.status, state: working ? ("working" as const) : ("idle" as const), logo: working ? ("working" as const) : ("idle" as const), chips: [{ text: "screenshot due", style: "default" as const }] };
  core.setState({
    status,
    live: { working: { text: "Running Checks", started_at: now - 123_000 } },
    panels: [{ id: "session", title: "Session", rows: [{ label: "Turns", text: "6" }, { label: "Server", text: "Kyro" }] }],
    desktop: {
      ...core.state.desktop,
      goal: {
        text: "Dark mode on every settings page, kept per member",
        status: "active",
        turns: 3,
        auto: 2,
        criteria: [
          { text: "npm test", proves: "the unit tests pass", last: "pass", met: true, when: new Date(now - 20_000).toISOString() },
          { text: "npm run lint", proves: "no lint errors", last: "pass", met: true, when: new Date(now - 180_000).toISOString() },
          { text: "npm run e2e -- settings", proves: "the toggle switches the theme and survives a reload", last: "fail: the toggle loses its state after a reload", met: false, when: new Date(now - 30_000).toISOString() },
          { text: "npm run e2e -- profile", proves: "the choice follows the member to another browser" },
        ],
      },
      pictures: [
        { path: "shots/results-768.png", sha: "c".repeat(64), turn: 3, tool: "screenshot", note: "two columns, every label fits", at: now - 60_000, number: 3, place: "/results", size: "768×1024", reviewed: true, review: { seen: "two columns, every label fits", wrong: "", missing: "" } },
        { path: "shots/results-390.png", sha: "b".repeat(64), turn: 3, tool: "screenshot", note: "the vote bars overflow the card at 390 wide", at: now - 90_000, number: 2, place: "/results", size: "390×844", reviewed: true, review: { seen: "", wrong: "the vote bars overflow the card at 390 wide", missing: "" } },
        { path: "shots/results-1280.png", sha: "a".repeat(64), turn: 2, tool: "screenshot", note: "bars and totals readable, no overflow", at: now - 120_000, number: 1, place: "/results", size: "1280×800", reviewed: true, review: { seen: "bars and totals readable, no overflow", wrong: "", missing: "/login not pictured yet" } },
        { sha: "d".repeat(64), turn: 1, tool: "browser", note: "the login page as it loaded", at: now - 400_000 },
      ],
      title: { state: "working", phase: "Review" },
      tip: "Add #20-45 after a file to attach just those lines",
    },
  });
}

/** "work" in a mock session fills it with work in progress. */
export const panelWorkScenario: Scenario = async ({ core, cmd }) => {
  if (cmd.type !== "send_message" || cmd.text.trim().toLowerCase() !== "work") return false;
  core.ack(cmd, { status: "accepted", what: "started" });
  fillWork(core);
  return true;
};

/** /rewind and /fork as the engine asks them: its pickers, answered with option ids. */
export const panelPickerScenario: Scenario = async ({ core, cmd }) => {
  const messages = ["Build the jobs panel from the plan, with a workflow.", "Add a dark mode toggle to the settings page and remember it per user."];
  if (cmd.type === "run_command" && (cmd.name === "rewind" || cmd.name === "fork")) {
    const rewind = cmd.name === "rewind";
    const options = rewind
      ? messages.map((m, i) => ({ id: "i" + i, label: m.slice(0, 40) + (m.length > 40 ? "…" : ""), description: i === 0 ? "12:04" : "11:40 · conversation only" }))
      : [{ id: "i0", label: "All of it", description: "a copy of the whole conversation" }, ...messages.map((m, i) => ({ id: "i" + (i + 1), label: "Before " + m.slice(0, 40), description: "12:04" }))];
    const id = core.add("picker", { title: rewind ? "Go back to before which message?" : "Fork a new session from where?", options, selected: "i0", kind_of: cmd.name });
    core.ack(cmd, { status: "prompt", what: "ran", prompt_id: id });
    return true;
  }
  if (cmd.type === "answer") {
    const it = core.item(cmd.request_id);
    const f = it?.fields as { title?: string; resolved?: unknown } | undefined;
    if (!it || it.kind !== "picker" || f?.resolved || !/which message|from where|Rewind to before/.test(f?.title ?? "")) return false;
    core.update(cmd.request_id, { resolved: cmd.dismiss ? { by: "remote", command_id: cmd.id, dismissed: true } : { by: "remote", command_id: cmd.id, option_id: cmd.option_id } });
    core.ack(cmd, { status: "accepted", what: "answered" });
    if (!cmd.dismiss && /which message/.test(f?.title ?? "")) {
      core.add("picker", {
        title: "Rewind to before: " + messages[Number((cmd.option_id ?? "i0").slice(1))],
        options: [
          { id: "i0", label: "Files and conversation", description: "put the files back and remove this message and all after it" },
          { id: "i1", label: "Files and conversation, keeping a note", description: "as files and conversation, and keep a short note of what was tried after it" },
          { id: "i2", label: "Conversation only", description: "remove this message and all after it; keep the files as they are" },
          { id: "i3", label: "Files only", description: "put the files back as they were; keep the conversation" },
        ],
        selected: "i0",
      });
    }
    return true;
  }
  return false;
};
