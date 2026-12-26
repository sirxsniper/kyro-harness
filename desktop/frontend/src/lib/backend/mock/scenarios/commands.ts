// Scenarios of slash commands and the desktop's own commands: /settings as
// its picker, /help as printed text, desktop.* with their results, in the
// shapes the real core gives (internal/tui/desktop_state.go).

import type { DesktopConfig, DesktopExtensions } from "../../../contract";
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
      { key: "statusline", label: "Status line", value: "off" },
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

const day = 86_400_000;
let memory: DesktopExtensions["memory"] = [
  { id: "20261226-091500", text: "The theme choice is saved on the member's profile, not only in the browser.", saved: Date.now() - 3_600_000 },
  { id: "20261220-101500", text: "Use php -S localhost:8123 for the dev server; 8080 is reserved.", saved: Date.now() - 6 * day },
  { id: "20261212-101500", text: "Members never load models; only Daniel presses Load on the console.", saved: Date.now() - 14 * day },
  { id: "20261203-101500", text: "The console runs in its own container; its address for the PC is pinned in three files there.", saved: Date.now() - 23 * day },
];

/** What desktop.config gives (the settings with no /settings row). */
const config: DesktopConfig = {
  goal_turns: 20,
  codemode: false,
  format: false,
  formatters: { ".py": "black -q {file}" },
  mcp_tools: "auto",
  other_skills: [
    { path: "~/.claude/skills", skills: 1 },
    { path: "~/.codex/skills", skills: 0 },
  ],
  hooks: [{ event: "post_tool", index: 0, match: "edit|write_file", command: "gofmt -w $KYRO_FILE" }],
  idle_compact_minutes: 10,
  idle_compact_percent: 15,
  device: "MATRIX, Kyro Desktop on Windows 11",
};

/** desktop.config set, as the core does it: what it said, or "!" and why not. */
function setConfig(name: string, v: never): string {
  const x = v as unknown;
  switch (name) {
    case "goal_turns":
      if (typeof x !== "number" || x < 0 || x > 1000) return "!The goal turn limit is a whole number from 0 to 1000.";
      config.goal_turns = x;
      return `Goal turn limit: ${x} automatic turns.`;
    case "codemode":
      config.codemode = !!x;
      return "Codemode: " + (x ? "on." : "off.");
    case "formatters":
      config.formatters = { ...(x as Record<string, string>) };
      return "Your own formatters saved.";
    case "mcp_tools":
      config.mcp_tools = x as DesktopConfig["mcp_tools"];
      return "MCP tools in the model's list saved (applies from the next start).";
    case "other_skills":
      config.other_skills = (x as string[]).map((path) => ({ path, skills: config.other_skills.find((o) => o.path === path)?.skills ?? 0 }));
      return "Other tools' skill folders saved.";
    case "hook_add": {
      const h = x as { event: string; match?: string; command: string };
      config.hooks = [...config.hooks, { ...h, index: config.hooks.filter((k) => k.event === h.event).length }];
      return "Hook added. Reload extensions to run it in this session.";
    }
    case "hook_remove": {
      const h = x as { event: string; index: number };
      config.hooks = config.hooks.filter((k) => !(k.event === h.event && k.index === h.index));
      return "Hook removed. Reload extensions to stop it in this session.";
    }
    case "rule_add":
      return "Rule saved. Reload extensions to use it in this session.";
  }
  return "!Kyro Desktop has no setting " + name + " to set here.";
}

/** What desktop.extensions gives, as the Extensions board shows it. */
function extensions(): DesktopExtensions {
  const home = "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop";
  return {
    mcp: [
      { name: "github", source: "user", transport: "http", target: "https://api.githubcopilot.com/mcp/", state: "connected", tools: Array.from({ length: 12 }, (_, i) => `github__tool_${i + 1}`), took_ms: 412, signed_in: true },
      { name: "proxmox", source: "plugin homelab-kit", transport: "http", target: "https://10.11.11.4:8006/mcp", state: "failed", tools: [], error: "your sign-in has ended", needs_sign_in: true },
      { name: "searxng", source: "user", transport: "http", target: "http://10.11.11.20:8888/mcp", state: "failed", tools: [], error: "connection refused" },
      { name: "postgres", source: "project", transport: "stdio", target: "npx -y @modelcontextprotocol/server-postgres", state: "off", tools: [] },
    ],
    skills: [
      { name: "frontend-design", description: "Distinctive, production-grade pages", source: "built-in", dir: "" },
      { name: "changelog-entry", description: "Write a changelog entry. Use when asked for one.", source: "plugin git-tools", dir: home + "\\plugins\\git-tools\\skills\\changelog-entry" },
      { name: "php-console", description: "How the console's PHP pages are laid out", source: "project", dir: "D:\\Projects\\kyro-console\\.kyro\\skills\\php-console" },
      { name: "pdf", description: "Read and make PDF files", source: "other (%USERPROFILE%\\.claude\\skills)", dir: "C:\\Users\\you\\.claude\\skills\\pdf" },
    ],
    hooks: [
      { event: "post_tool", what: "after a tool runs; what it prints goes to the model", tool: true, hooks: [{ match: "edit|write_file", command: "npm run lint --silent", plugin: "review-kit" }] },
      { event: "stop", what: "when a turn ends", tool: false, hooks: [{ command: "notify-send done" }] },
    ],
    guides: [{ name: "no-port-8080", when: "command", source: "user", file: home + "\\guides\\no-port-8080.md" }],
    plugins: [
      { name: "git-tools", version: "1.2.0", description: "Git helpers", scope: "user", state: "on", dir: home + "\\plugins\\git-tools", adds: "1 skill, 1 command", runs_programs: false, skills: ["changelog-entry"], commands: ["/changelog"], mcp: [], hooks: 0, themes: [], warnings: [] },
      { name: "homelab-kit", version: "0.4.1", description: "Proxmox and the home lab", scope: "user", state: "on", dir: home + "\\plugins\\homelab-kit", adds: "1 MCP server, 1 theme", runs_programs: true, skills: [], commands: [], mcp: ["proxmox"], hooks: 0, themes: ["dusk"], warnings: [] },
      { name: "review-kit", version: "2.0.0", description: "Reviews in the house style", scope: "project", state: "on", dir: "D:\\Projects\\kyro-console\\.kyro\\plugins\\review-kit", adds: "1 command, 1 hook", runs_programs: true, skills: [], commands: ["/house-review"], mcp: [], hooks: 1, themes: [], warnings: [] },
      { name: "review-kit", version: "1.0.0", description: "Reviews in the house style", scope: "user", state: "replaced", dir: home + "\\plugins\\review-kit", adds: "1 command", runs_programs: false, skills: [], commands: ["/house-review"], mcp: [], hooks: 0, themes: [], warnings: [] },
      { name: "old-notes", version: "", description: "", scope: "user", state: "problem", dir: home + "\\plugins\\old-notes", adds: "nothing", runs_programs: false, skills: [], commands: [], mcp: [], hooks: 0, themes: [], warnings: [], problem: "plugin.json has no name" },
    ],
    commands: [
      { name: "changelog", description: "Add a changelog entry", source: "plugin git-tools" },
      { name: "deploy-check", description: "Check the console before a deploy", source: "user" },
      { name: "house-review", description: "Review in the house style", source: "plugin review-kit" },
    ],
    agents: [
      { name: "security-reviewer", description: "Finds what an attacker would", path: home + "\\agents\\security-reviewer.md", edits: false },
      { name: "php-fixer", description: "Fixes PHP pages to the console's style", path: "D:\\Projects\\kyro-console\\.kyro\\agents\\php-fixer.md", edits: true, model: "Kyro/flash-next" },
    ],
    memory,
    code: [
      { name: "gopls", lang: "Go", installed: true, command: "gopls" },
      { name: "typescript-language-server", lang: "TypeScript and JavaScript", installed: true, command: "typescript-language-server" },
      { name: "pyright", lang: "Python", installed: false, command: "" },
      { name: "intelephense", lang: "PHP", installed: true, command: "intelephense" },
    ],
    untrusted: false,
    dirs: { plugins: home + "\\plugins", skills: home + "\\skills", commands: home + "\\commands", agents: home + "\\agents", project_plugins: "D:\\Projects\\kyro-console\\.kyro\\plugins" },
  };
}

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
            { key: "system", label: "System prompt, tools and notes", tokens: 21000 },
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
      case "desktop.extensions":
        result = extensions();
        break;
      case "desktop.memory": {
        const text = cmd.value?.text?.trim() ?? "";
        if (cmd.args === "add" && text) memory = [{ id: String(Date.now()), text, saved: Date.now() }, ...memory];
        else if (cmd.args === "change" && text) memory = memory.map((n) => (n.id === cmd.name ? { ...n, text } : n));
        else if (cmd.args === "delete") memory = memory.filter((n) => n.id !== cmd.name);
        else {
          core.ack(cmd, { status: "refused", what: "refused", message: "desktop.memory takes add, change or delete." });
          return true;
        }
        core.add("notice", { text: { add: "Memory saved: ", change: "Memory changed: ", delete: "Memory deleted: " }[cmd.args] + text.slice(0, 80), level: "ok" });
        result = { memory };
        break;
      }
      case "desktop.config": {
        if (cmd.args === "describe") {
          const p = String(cmd.value ?? "").trim();
          const m = /^(\w+)\((.*)\)$/.exec(p);
          result = { reads: !p ? "" : m ? `${m[1] === "Bash" ? "running" : m[1] === "Edit" ? "editing" : "using " + m[1]} ${m[2].replace(/:\*$/, "")}` : p };
          break;
        }
        if (cmd.args === "set") {
          const v = cmd.value as never;
          const said = setConfig(cmd.name ?? "", v);
          if (said.startsWith("!")) {
            core.ack(cmd, { status: "refused", what: "refused", message: said.slice(1) });
            return true;
          }
          core.ack(cmd, { status: "accepted", what: "done", result: config, lines: [{ level: "ok", text: said }] });
          return true;
        }
        result = config;
        break;
      }
    }
    core.ack(cmd, { status: "accepted", what: "done", result });
    return true;
  }
  return false;
};
