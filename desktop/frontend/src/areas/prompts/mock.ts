// The prompts area's mock scenarios: every card, guard, question, dialog
// and line it draws, in the shapes the engine sends (remote_prompts.go,
// boxes.go, tools/plans.go, tools/goal.go, tools/flow.go, onboard.go,
// rewind.go, repomap.go). Send one of these words in a mock session:
//
//   perm edit · perm new · perm shell · perm rm · perm checks · perm mcp ·
//   guard stop · guard account · guard runas · guard desktop · guard kyro ·
//   ask · ask text · plan · goal · checks · wfstop · trust · fork · signin ·
//   mcp signin · pick · pick long · key · notices · goal state
//
// and run_command repomap shows the code map. The registry
// (lib/backend/mock/scenarios/index.ts) can take promptScenarios; the dev
// page adds them to its cores with addPromptScenarios.

import type { Backend, SessionEvent } from "../../lib/contract";
import type { MockCore, Scenario } from "../../lib/backend/mock/core";

const editDiff = [
  "+1 @import url(\"theme.css\");",
  " 2 ",
  " 3 .settings { display: grid; gap: 24px; }",
  " 4 .settings h2 { font-size: 15px; }",
  " … ",
  " 13 .settings-panel {",
  "-14   background: #fff; color: #1f2328;",
  "+14   background: var(--surface); color: var(--text);",
  "-15   border: 1px solid #d0d7de;",
  "+15   border: 1px solid var(--line);",
  " 16 }",
  " … ",
  " 30 .settings-row {",
  "-31   color: #57606a;",
  "+31   color: var(--text-2);",
  " 32 }",
  " … ",
  " 44 .toggle {",
  "-45   background: #eaeef2;",
  "+45   background: var(--surface-3);",
  " 46 }",
].join("\n");

const newFile = Array.from({ length: 40 }, (_, i) => `+${i + 1} ${i === 0 ? ":root {" : i === 39 ? "}" : `  --token-${i}: #${(i * 99999).toString(16).padStart(6, "0").slice(0, 6)};`}`).join("\n");

const planMd = `# Dark mode for the settings page

## Goal
A dark mode toggle on the settings page, saved per member.

## Facts and decisions
Saved on the member's profile (your answer). Tokens live in \`web/theme.css\`.

## Scope
Settings page only; other pages follow the tokens later.

## Changes
\`web/theme.css\` (new), \`web/settings.css\`, \`web/settings.js\`, \`api/profile.js\` (+ theme field), a migration.

## Tests
\`tests/settings.test.js\`, \`tests/e2e/settings.spec.ts\`

## Checks
- \`npm test\`: the unit tests pass
- \`npm run lint\`: no lint errors
- \`npm run e2e -- settings\`: the toggle works

## Risks
Old cached CSS on members' browsers; a migration on a busy table.`;

const goalMd = `Goal: Dark mode on every settings page, kept per member

1. \`npm test\`: the unit tests pass
2. \`npm run lint\`: no lint errors
3. \`npm run e2e -- settings\`: the toggle switches the theme and survives a reload
4. \`npm run e2e -- profile\`: the choice follows the member to another browser
`;

const checksMd = "## Now\n- `npm test`\n- `npm run lint`\n- `npm run e2e`\n\n## Proposed\n- `npm test`\n- `npm run lint`\n- `npm run e2e -- settings`\n";

const map = `Map of 214 code files, the most used by other code first
web/settings.js (used by 6 files)
  12: initTheme()
  40: saveTheme(choice)
  58: loadProfile()
web/settings.css (used by 3 files)
  1: .settings
  14: .theme-toggle
  30: [data-theme="dark"]
api/profile.js (used by 9 files)
  8: getProfile(id)
  31: updateProfile(id, fields)
tests/settings.test.js
  1: describe("settings theme")
[the map leaves out every code file after the first 40]`;

const yes = (label: string) => ({ id: "once", label, style: "primary" });
const always = (what: string) => ({ id: "always", label: `Yes, and don't ask again for ${what} in this project` });
const no = { id: "no", label: "No, and tell Kyro what to do instead", style: "danger", with_text: true };

function permission(core: MockCore, word: string): boolean {
  const add = (f: Record<string, unknown>) => core.add("permission", f);
  switch (word) {
    case "perm edit":
      add({
        title: "Change this file?", tool: "edit", summary: "web/settings.css", category: "edit", reason: "edits files",
        sub: "builder · agent 4", remember: "edits", waiting: 1, input: { file_path: "web/settings.css" },
        preview: { path: "web/settings.css", added: 42, removed: 6, new_file: false, diff_format: "numbered", diff: editDiff },
        options: [yes("Yes, change it"), always("edits"), no],
      });
      return true;
    case "perm new":
      add({
        title: "Change this file?", tool: "write_file", summary: "web/theme.css", category: "edit", reason: "edits files", remember: "edits",
        input: { file_path: "web/theme.css" },
        preview: { path: "web/theme.css", added: 40, removed: 0, new_file: true, diff_format: "numbered", diff: newFile },
        options: [yes("Yes, change it"), always("edits"), no],
      });
      return true;
    case "perm shell":
      add({
        title: "Run this command?", tool: "run_shell_command", summary: "git push origin dark-settings", category: "leave",
        reason: "sends something off this machine", detail: "git push", remember: "`git push`",
        input: { command: "git push origin dark-settings" },
        options: [yes("Yes, run it"), always("`git push`"), no],
      });
      return true;
    case "perm rm":
      add({
        title: "Run this command?", tool: "run_shell_command", summary: "npm run build && rm -rf dist/old", category: "delete",
        reason: "deletes files", detail: "rm -rf dist/old", remember: "`rm -rf`",
        input: { command: "npm run build\nrm -rf dist/old", directory: "D:\\Projects\\kyro-console\\web" },
        options: [yes("Yes, run it"), always("`rm -rf`"), no],
      });
      return true;
    case "perm checks":
      add({
        title: "Allow Try?", tool: "try_checks", summary: "3 checks", category: "shell", reason: "runs a command", remember: "these checks",
        input: { where: "copy", checks: ["npm test", "npm run lint", "npm run e2e -- settings"] },
        options: [yes("Yes"), always("these checks"), no],
      });
      return true;
    case "perm mcp":
      add({
        title: "Allow create_issue?", tool: "github__create_issue", summary: "Dark mode follow-ups · 3 tasks", category: "leave",
        reason: "uses an outside tool", remember: "`github__create_issue`",
        options: [yes("Yes"), always("`github__create_issue`"), no],
      });
      return true;
  }
  return false;
}

function guard(core: MockCore, word: string): boolean {
  const add = (f: Record<string, unknown>) =>
    core.add("permission", { ...f, options: [yes(f.tool === "edit" ? "Yes, change it" : f.tool === "run_shell_command" ? "Yes, run it" : "Yes"), no] });
  switch (word) {
    case "guard stop":
      add({
        title: "Run this command?", tool: "run_shell_command", summary: "Stop-Process -Name node -Force", category: "stop-other",
        reason: "It would stop: node.exe (pid 4120), started by you at 09:12, listening on :3000", input: { command: "Stop-Process -Name node -Force" },
      });
      return true;
    case "guard account":
      add({
        title: "Run this command?", tool: "run_shell_command", summary: "net user builder /add", category: "account",
        reason: "Add the user account builder?", input: { command: "net user builder /add" },
      });
      return true;
    case "guard runas":
      add({
        title: "Run this command?", tool: "run_shell_command", summary: "Start-Process pwsh -Verb RunAs", category: "run-as",
        reason: "Run pwsh as an administrator? It gets more rights than Kyro has.", input: { command: "Start-Process pwsh -Verb RunAs -ArgumentList '-File fix.ps1'" },
      });
      return true;
    case "guard desktop":
      add({
        title: "Allow Browser?", tool: "run_shell_command", summary: "nircmd sendkeypress ctrl+s", category: "desktop-input",
        reason: "Press keys or click on the desktop (ctrl+s)? It reaches your own windows and prompts.", input: { command: "nircmd sendkeypress ctrl+s" },
      });
      return true;
    case "guard kyro":
      add({
        title: "Change this file?", tool: "edit", summary: "KYRO.md", category: "kyro", reason: "changes one of Kyro's own files: asked every time",
        input: { file_path: "KYRO.md" },
        preview: { path: "KYRO.md", added: 2, removed: 1, new_file: false, diff_format: "numbered", diff: " 8 ## Checks\n-9 - npm test\n+9 - npm test (the unit tests)\n+10 - npm run e2e -- settings\n 11 " },
      });
      return true;
  }
  return false;
}

function questions(core: MockCore, word: string): boolean {
  switch (word) {
    case "ask":
      core.add("question", {
        header: "Storage", text: "Where should the theme choice be saved?", allow_text: true, text_max: 4000,
        text_label: "Something else", placeholder: "type your own answer",
        options: [
          { id: "o0", label: "On the member's profile", description: "Follows them across devices; needs a profile field and a migration", recommended: true },
          { id: "o1", label: "In the browser only", description: "Simplest; resets on a new device or browser" },
          { id: "o2", label: "Both", description: "Profile first, the browser as a fallback while signed out" },
        ],
      });
      return true;
    case "ask text":
      core.add("question", { header: "Name", text: "What should the new page be called?", allow_text: true, text_max: 4000, text_label: "Something else", placeholder: "type your own answer" });
      return true;
    case "plan": {
      const doc = core.add("document", { header: "Plan", text: planMd });
      core.add("question", {
        header: "Plan", document: doc, allow_text: true, text_max: 4000, text_label: "Change it", placeholder: "say what to change",
        text: "Approve this plan (.kyro/plans/dark-settings.md)?\nA fresh reviewer read this plan: 2 points fixed, 1 turned down (the toggle stays on the settings page, not the header).",
        options: [
          { id: "o0", label: "Build it with a workflow", description: "build, critique, review, fix, final checks; recommended for bigger work", recommended: true },
          { id: "o1", label: "Build it now", description: "no workflow; recommended for small work" },
          { id: "o2", label: "Keep it for later", description: "approved as it is; /build builds it" },
        ],
      });
      return true;
    }
    case "goal": {
      const doc = core.add("document", { header: "Goal", text: goalMd });
      core.add("question", {
        header: "Goal", document: doc, allow_text: true, text_max: 4000, text_label: "Change them", placeholder: "say what to change",
        text: "Are these the success criteria for this goal? Kyro runs each one on every verify. The goal is met only when all of them pass after the last change.",
        options: [{ id: "o0", label: "Yes, these are right", description: "Kyro records them and the work starts", recommended: true }],
      });
      return true;
    }
    case "checks": {
      const doc = core.add("document", { header: "Checks", text: checksMd });
      core.add("question", {
        header: "Checks", document: doc, allow_text: true, text_max: 4000, text_label: "Keep them", placeholder: "say why",
        text: "Change the workflow's checks? Reason given: the e2e suite needs a running server.",
        options: [{ id: "o0", label: "Change them", description: "verify runs the proposed list from now on" }],
      });
      return true;
    }
    case "wfstop":
      core.add("question", {
        header: "Workflow", allow_text: true, text_max: 4000, text_label: "Keep going", placeholder: "say why",
        text: "Stop the workflow in the Review phase? Reason given: the plan missed the mobile layout.",
        options: [{ id: "o0", label: "Stop it", description: "agents it started stop too; files stay as they are" }],
      });
      return true;
  }
  return false;
}

function pickers(core: MockCore, word: string): boolean {
  switch (word) {
    case "trust":
      core.add("picker", {
        title:
          "Do you trust the files in this folder?\nC:\\Users\\you\n\nKyro will read files and run commands here, and edit them when you allow it.\nFiles in this folder (KYRO.md, AGENTS.md, CLAUDE.md, .kyro/settings.json, .kyro/commands) can change what Kyro does.\n\n! This is your home folder. Kyro could work on everything in it. Better to start Kyro inside a project folder.",
        required: true, selected: "i0",
        options: [{ id: "i0", label: "Yes, trust this folder" }, { id: "i1", label: "No, exit" }],
      });
      return true;
    case "fork":
      core.add("picker", {
        title: "Fork a new session from where? (from before a message, it comes back to change)", selected: "i0",
        options: [
          { id: "i0", label: "All of it", description: "a copy of the whole conversation" },
          { id: "i1", label: "Before Add a dark mode toggle to the settings page", description: "12:04" },
          { id: "i2", label: "Before Make the toggle remember its choice", description: "11:52" },
        ],
      });
      return true;
    case "pick":
      core.add("picker", {
        title: "Choose a model", filter: true, selected: "i0",
        options: [
          { id: "i0", label: "Flash-Next", description: "256K · tools · loaded", group: "Kyro", current: true },
          { id: "i1", label: "Nova", description: "1M · tools · vision", group: "Kyro" },
          { id: "i2", label: "gpt-5.5", description: "400K · tools · vision", group: "OpenAI" },
          { id: "i3", label: "o9-mini", description: "Only on the console's paid plan", group: "OpenAI", disabled: true },
        ],
        actions: [{ id: "v", label: "Use as the vision model" }, { id: "s", label: "Use for subagents" }],
      });
      return true;
    case "pick long":
      core.add("picker", {
        title: "Resume a conversation", filter: true, selected: "i0",
        options: Array.from({ length: 320 }, (_, i) => ({ id: "i" + i, label: `Conversation ${i + 1}: ${["dark mode", "login redirect", "members paging", "poll counting"][i % 4]}`, description: `${i + 1} turns · ${i}h ago` })),
      });
      return true;
    case "signin":
      core.add("picker", {
        title:
          "Sign in to your Kyro console\n\n╭──────────────────────────────────────────╮\n│  Code     ABCD-EFGH                      │\n│  Address  https://kyro.skynest.uk/device │\n╰──────────────────────────────────────────╯\n\nThe page is open in your browser: check the code matches, then confirm it.\n\n⠋ Waiting for you to confirm · the code works for 9 min",
        selected: "i0",
        options: [
          { id: "i0", label: "Open the page again", description: "in your browser" },
          { id: "i1", label: "Stop", description: "stop waiting; nothing is saved" },
        ],
      });
      return true;
    case "mcp signin":
      core.add("picker", {
        title:
          "Sign in to the MCP server github\n\nThe page is on github.com\n\nThe page is open in your browser: sign in there and Kyro goes on by itself.\n\n⠋ Waiting for you to sign in",
        selected: "i0",
        options: [
          { id: "i0", label: "Open the page again", description: "in your browser" },
          { id: "i1", label: "Copy the address", description: "to open it in another browser" },
          { id: "i2", label: "Paste the address it came back to", description: "when the browser is on another computer" },
          { id: "i3", label: "Stop", description: "stop waiting; nothing is saved" },
        ],
      });
      return true;
    case "key":
      core.add("field", { label: "API key for OpenAI", hint: "Stored in Windows Credential Manager, never in a settings file.", mask: true, text_max: 4096 });
      return true;
  }
  return false;
}

function lines(core: MockCore, word: string): boolean {
  if (word === "notices") {
    core.add("notice", { text: "Stopped. Tell Kyro what to do differently.", level: "info", hint: "Your messages Kyro had not read are back in the message box.", tag: "stopped" });
    core.add("notice", { text: "Retrying in 3s · the server dropped the connection", level: "warn" });
    core.add("notice", { text: "Kyro could not reach Kyro console.", level: "error", hint: "Send a message to try again, or change the server in Settings." });
    core.add("notice", { text: "Nova is ready after 58 s.", level: "ok" });
    core.add("notice", { text: "Weekly limit reached · resets Mon 09:00", level: "limit", tag: "weekly_limit" });
    core.add("notice", { text: "Bypass on", level: "info", tag: "bypass" });
    core.add("notice", { text: "Goal · automatic turn 3 of 20 · 1 criterion still failing: npm run e2e -- settings", level: "info", tag: "goal" });
    core.add("goal", { card: "met", text: "Dark mode on every settings page, kept per member", status: "met", turns: 6 });
    return true;
  }
  if (word === "goal state") {
    core.setState({
      desktop: {
        ...core.state.desktop,
        goal: {
          text: "Dark mode on every settings page, kept per member", status: "active", turns: 3, auto: 2,
          criteria: [
            { text: "npm test", proves: "the unit tests pass", last: "pass", when: "just now" },
            { text: "npm run lint", proves: "no lint errors", last: "pass", when: "3m ago" },
            { text: "npm run e2e -- settings", proves: "the toggle loses its state after a reload", last: "fail", when: "just now" },
            { text: "npm run e2e -- profile", proves: "the choice follows the member" },
          ],
        },
      },
    });
    return true;
  }
  return false;
}

/** The area's scenarios, in the order a mock core tries them. */
export const promptScenarios: Scenario[] = [
  ({ core, cmd }) => {
    if (cmd.type === "run_command" && cmd.name === "repomap") {
      core.ack(cmd, { status: "accepted", what: "ran" });
      void core.wait(400).then(() => core.add("command_output", { text: map }));
      return true;
    }
    if (cmd.type === "run_command" && cmd.name === "goal" && core.state.desktop.goal) {
      const g = core.state.desktop.goal;
      const status = cmd.args === "pause" ? "paused" : cmd.args === "resume" ? "active" : g.status;
      core.setState({ desktop: { ...core.state.desktop, goal: cmd.args === "clear" ? undefined : { ...g, status } } });
      core.ack(cmd, { status: "accepted", what: "ran" });
      return true;
    }
    if (cmd.type !== "send_message") return false;
    const word = cmd.text.trim().toLowerCase();
    const before = core.state.status.state;
    const took = permission(core, word) || guard(core, word) || questions(core, word) || pickers(core, word) || lines(core, word);
    if (!took) return false;
    core.ack(cmd, { status: "accepted", what: "started" });
    if (word !== "notices" && word !== "goal state") core.status({ state: "waiting" });
    else core.status({ state: before });
    return true;
  },
];

/** Puts the area's scenarios first in every mock core a backend starts. */
export function addPromptScenarios(backend: Backend & { cores?: Map<string, MockCore> }): () => void {
  return backend.on("kd:session", (e: SessionEvent) => {
    const core = backend.cores?.get(e.session);
    if (core && e.what === "started" && !core.scenarios.includes(promptScenarios[0])) core.scenarios.unshift(...promptScenarios);
  });
}
