// Scenarios of slash commands and the desktop's own commands: /settings as
// its picker, /help as printed text, desktop.* with their results, in the
// shapes the real core gives (internal/tui/desktop_state.go).

import type { Scenario } from "../core";

const numbered = [
  " … ",
  " 14 .settings { padding: 24px; }",
  "-15 .settings { background: #fff; }",
  "+15 .settings { background: var(--surface); }",
  "+16 .settings { color: var(--text); }",
  " 17 ",
].join("\n");

const turns = [
  { index: 0, text: "Add a dark mode toggle to the settings page", when: Date.now() - 3_600_000, files: 2, undone: false, open: false },
  { index: 1, text: "Make the toggle remember its choice", when: Date.now() - 600_000, files: 1, undone: false, open: false },
];

const settingsGroups = [
  {
    name: "Model",
    rows: [
      { key: "model", label: "Model", value: "Kyro/flash-next" },
      { key: "vision", label: "Vision model", value: "automatic (a model on your servers that reads images)" },
      { key: "submodel", label: "Subagent model", value: "same as main" },
      { key: "agents", label: "Subagents at once", value: "auto (3 on Kyro)" },
      { key: "effort", label: "Reasoning effort", value: "high" },
      { key: "ultracode", label: "Ultracode", value: "off" },
      { key: "filters", label: "Filter", value: "on" },
      { key: "ctxlimit", label: "Context window", value: "all the server reports" },
    ],
  },
  {
    name: "Behaviour",
    rows: [
      { key: "mode", label: "Default mode", value: "Ask" },
      { key: "thinking", label: "Thinking", value: "collapsed", desktop: "own" as const },
      { key: "alerts", label: "Alerts", value: "bell and notification" },
      { key: "idlecompact", label: "Compact when idle", value: "after 30 min idle, past 50%" },
      { key: "format", label: "Format after edits", value: "off" },
      { key: "planreview", label: "Review plans before approval", value: "off" },
      { key: "benchopen", label: "Open bench results in the browser", value: "on: what a bench made, then its report" },
      { key: "idle", label: "Wait for a silent server", value: "10 min" },
      { key: "updates", label: "Updates", value: "tell me", desktop: "hidden" as const },
    ],
  },
  {
    name: "Screen",
    rows: [
      { key: "screen", label: "Screen layout", value: "full window", desktop: "hidden" as const },
      { key: "theme", label: "Theme", value: "kyro", desktop: "hidden" as const },
      { key: "colours", label: "Colours", value: "auto", desktop: "hidden" as const },
      { key: "statusline", label: "Status line", value: "off", desktop: "hidden" as const },
      { key: "pictures", label: "Pictures in the conversation", value: "auto", desktop: "hidden" as const },
      { key: "motion", label: "Motion", value: "full: the logo and Bypass move", desktop: "own" as const },
    ],
  },
  {
    name: "Connections",
    rows: [
      { key: "servers", label: "Servers and keys", value: "2 servers" },
      { key: "exa", label: "Web search key (Exa)", value: "free, no key" },
      { key: "mcp", label: "MCP servers", value: "1 connected · turn on or off, reconnect, sign in" },
      { key: "skills", label: "Skills", value: "4 · view only" },
      { key: "hooks", label: "Hooks", value: "0 · view only" },
      { key: "plugins", label: "Plugins", value: "1 · turn on or off" },
    ],
  },
  {
    name: "Safety",
    rows: [
      { key: "rules", label: "Permission rules", value: "3 yours · 1 this project" },
      { key: "trusted", label: "Trusted folders", value: "4" },
      { key: "disasters", label: "Disaster block in Bypass mode", value: "on" },
      { key: "sandbox", label: "Sandbox", value: "off" },
    ],
  },
];

export const commands: Scenario = async ({ core, cmd }) => {
  if (cmd.type === "run_command") {
    switch (cmd.name) {
      case "settings":
      case "config":
        core.add("picker", {
          title: "Settings",
          options: settingsGroups.flatMap((g) =>
            g.rows.filter((r) => !("desktop" in r) || r.desktop !== "hidden").map((r) => ({ label: r.label, description: r.value, group: g.name })),
          ).map((o, i) => ({ id: "i" + i, ...o })),
          selected: "i0",
        });
        core.ack(cmd, { status: "prompt", what: "ran", prompt_id: "p" });
        return true;
      default:
        core.add("command_output", { text: `/${cmd.name}${cmd.args ? " " + cmd.args : ""}: (the mock prints this)` });
        core.ack(cmd, { status: "accepted", what: "ran" });
        return true;
    }
  }
  if (cmd.type.startsWith("desktop.")) {
    let result: unknown = {};
    switch (cmd.type) {
      case "desktop.changes": {
        const scope = cmd.args ?? "turn";
        const turn = scope === "earlier" ? (cmd.value?.turn ?? 0) : turns.length - 1;
        result = {
          scope,
          name: { turn: "this turn", earlier: "an earlier turn", session: "this session", uncommitted: "not committed yet" }[scope],
          turn: scope === "turn" || scope === "earlier" ? turn : undefined,
          files: [
            { path: "web/settings.css", status: "M", added: 2, removed: 1, binary: false, diff: numbered, diff_format: "numbered" },
            { path: "web/theme.js", status: "A", new: true, added: 12, removed: 0, binary: false, diff: "+1 export const theme = {};", diff_format: "numbered" },
          ],
          more: 0,
          added: 14,
          removed: 1,
          turns,
        };
        break;
      }
      case "desktop.pictures":
        result = { pictures: core.state.desktop.pictures };
        break;
      case "desktop.copy":
        result = { text: cmd.args?.startsWith("code") ? ".settings { background: var(--surface); }" : "Done: the toggle is under Appearance." };
        break;
      case "desktop.settings":
        result = { groups: settingsGroups };
        break;
      case "desktop.setting":
        core.add("picker", { title: "Default mode", options: [{ id: "i0", label: "Ask", current: true }, { id: "i1", label: "Auto" }], selected: "i0" });
        core.ack(cmd, { status: "prompt", what: "done", prompt_id: "p" });
        return true;
      case "desktop.context":
        result = {
          rows: [
            { key: "system", label: "System prompt, tools, notes", tokens: 21000 },
            { key: "summary", label: "Summary of earlier turns", tokens: 0 },
            { key: "conversation", label: "Conversation", tokens: 48000 },
            { key: "tools", label: "Tool output", tokens: 28000 },
            { key: "free", label: "Free", tokens: 165144 },
          ],
          used: 97000,
          max: 262144,
          compact_at: 235929,
          window_from_server: true,
          cache_percent: 92,
          model: "Flash-Next",
          subagents: "3 at once on Kyro",
        };
        break;
      case "desktop.state":
        result = core.state.desktop;
        break;
    }
    core.ack(cmd, { status: "accepted", what: "done", result });
    return true;
  }
  return false;
};
