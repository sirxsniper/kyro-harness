// Every slash command as Kyro Desktop shows it: the design spec's catalogue
// (8b) in the desktop's words, with icons, keys, usage lines and the names
// from other tools, merged with what the session's `commands` part says
// (its own descriptions, your commands, skills, what waits while Kyro
// works). The slash menu and the palette both read this list; how a
// command runs (the engine, or the window's own view) is `how`.

import type { CommandInfo } from "../../lib/contract";
import type { IconName } from "../../lib/ui/icons";

export type Group = "Work" | "Your commands" | "Skills" | "Session" | "Project" | "Settings";

export const groupOrder: Group[] = ["Work", "Your commands", "Skills", "Session", "Project", "Settings"];

/** How a command runs from the window:
 * engine: run_command; view: a view of the window (settings, changes…);
 * composer: changes the message box (goal mode, side question, /name);
 * options / context: opens that popover; copy: desktop.copy; quit: quits. */
export type How = "engine" | "view" | "composer" | "options" | "context" | "copy" | "quit";

export interface Cmd {
  name: string;
  description: string;
  group: Group;
  icon: IconName;
  /** The window's key for it ("Ctrl D"). */
  key?: string;
  /** "/diff [turn | earlier | session | uncommitted] · empty: this turn" */
  usage?: string;
  /** Names from other tools that find it (clear → new). */
  aliases?: string[];
  /** Arguments it takes (the menu's sub-rows). */
  choices?: string[];
  /** Not while Kyro works. */
  waits?: boolean;
  /** A tag at the row's right: project, user, plugin: git-tools, built in. */
  tag?: string;
  how: How;
  /** The view it opens (how "view"). */
  view?: string;
  /** Needs an argument: with none, the menu writes "/name " in the box. */
  needsArgs?: boolean;
  /** Shown only when the session's commands part lists it (ultracode, filter). */
  offered?: boolean;
  /** The Settings section that shows what the command lists (the terminal
   * prints it as a box): opened when it is typed alone or with "list";
   * its other verbs ("/mcp off github") the engine runs. */
  settings?: string;
}

const c = (name: string, group: Group, icon: IconName, description: string, more: Partial<Cmd> = {}): Cmd => ({
  name,
  group,
  icon,
  description,
  how: "engine",
  ...more,
});

/** The desktop's catalogue (design spec 8b), in its order. */
export const catalogue: Cmd[] = [
  c("plan", "Work", "tasks", "Find out what the work needs, ask you what only you decide, and write a plan to approve", {
    usage: "/plan [what the work is] · empty: the conversation so far",
    waits: true,
  }),
  c("build", "Work", "workflow", "Build a plan from .kyro/plans/ with a workflow: build, critique, review, fix, final checks", {
    usage: "/build [plan name or path] · empty: the latest plan",
    waits: true,
  }),
  c("goal", "Work", "target", "Work until a goal is met, the success criteria agreed first", {
    usage: "/goal [what must be true] · status · pause · resume · clear",
    choices: ["status", "pause", "resume", "clear"],
    how: "composer",
  }),
  // the engine's /checklist (docs/checklist.md): shown once the session lists it
  c("checklist", "Work", "checks", "The locked checklist of a big task: every item and how Kyro proved it", {
    usage: "/checklist · off: drop the list",
    choices: ["off"],
    offered: true,
  }),
  c("review", "Work", "eye", "Fresh-eyes review by a reviewer with a clean context: verdict, findings, fixes", {
    usage: "/review [what to look at] · empty: the changes so far · a reviewer with a fresh context",
    waits: true,
  }),
  c("init", "Work", "book", "Write KYRO.md for this project", { usage: "/init [anything KYRO.md must say]", waits: true }),

  c("context", "Session", "info", "What fills the context window", { key: "Ctrl I", aliases: ["status", "cost"], how: "context", usage: "/context · what fills the context window" }),
  c("compact", "Session", "thinking", "Summarise older turns now", { usage: "/compact [what the summary must keep word for word]", waits: true }),
  c("reload", "Session", "refresh", "Load skills, plugins, commands, hooks and rules again", { usage: "/reload · the conversation goes on", waits: true }),
  c("diff", "Session", "changes", "Review the changes", {
    key: "Ctrl D",
    usage: "/diff [turn | earlier | session | uncommitted] · empty: this turn",
    choices: ["turn", "earlier", "session", "uncommitted"],
    how: "view",
    view: "changes",
  }),
  c("undo", "Session", "undo", "Restore the files of the last turn", { usage: "/undo · restores the last turn's files", waits: true }),
  c("redo", "Session", "redo", "Take back the last undo", { usage: "/redo · until the next turn", waits: true }),
  c("rewind", "Session", "rewind", "Go back to before an earlier message", { key: "Esc Esc", usage: "/rewind · go back to before an earlier message · Esc Esc", waits: true }),
  c("fork", "Session", "fork", "Start a new session from an earlier message", { usage: "/fork · the original session is kept", waits: true }),
  c("name", "Session", "pen", "Name this session", { key: "F2", aliases: ["rename"], usage: "/name <name>", needsArgs: true, how: "composer" }),
  c("host", "Session", "host", "Run the tools on another machine over ssh", { usage: "/host [user@host[:/path] | off] · alone: the machines Kyro worked on", waits: true }),
  c("copy", "Session", "copy", "Copy a reply or its code", { key: "Ctrl Shift C", usage: "/copy [n | code [n]] · empty: the last reply", how: "copy" }),
  c("btw", "Session", "help", "Ask a side question, kept out of the conversation", { usage: "/btw [question] · answered beside the work, nothing kept", how: "composer" }),
  c("search", "Session", "search", "Find words in this conversation", { key: "Ctrl F", aliases: ["find"], usage: "/search <words>", how: "view", view: "find" }),
  c("remote-control", "Session", "remote", "Share this session to your phone", { aliases: ["rc"], usage: "/remote-control [on | off | status]", choices: ["off", "status"] }),
  c("resume", "Session", "history", "Open an earlier session", { key: "Ctrl H", aliases: ["sessions", "history"], how: "view", view: "sessions", usage: "/resume · open an earlier session of this project" }),
  c("new", "Session", "plus", "Start a clean session", { key: "Ctrl N", aliases: ["clear"], usage: "/new · the last one is saved for /resume", waits: true }),
  c("export", "Session", "export", "Save the conversation as Markdown or a web page", { usage: "/export [md | html]", choices: ["md", "html"] }),

  c("memory", "Project", "note", "What Kyro remembers between conversations: notes, machines", { usage: "/memory" }),
  c("instructions", "Project", "book", "Lines Kyro follows, yours and this project's", { usage: "/instructions" }),
  c("jobs", "Project", "job", "Background jobs and agents", { key: "Ctrl E", how: "view", view: "work", usage: "/jobs [stop <n> | stop all | stop bench]" }),
  c("repomap", "Project", "map", "The code map Kyro gives the model", { usage: "/repomap [path, word or symbol]" }),
  c("worktree", "Project", "worktree", "A session in a git worktree of its own", { aliases: ["worktrees"], usage: "/worktree [new [name] | list]", choices: ["new", "list"] }),
  c("bench", "Project", "bench", "Test Kyro on real work beside the conversation", { usage: "/bench [test]" }),
  c("mcp", "Project", "plug", "MCP servers", { settings: "mcp", usage: "/mcp [name] · on | off | reconnect | login | logout <name> · empty: Settings › Extensions" }),
  c("skills", "Project", "sparkle", "Skills: turn on or off, add from a link", { settings: "skills", usage: "/skills · Settings › Skills" }),
  c("hooks", "Project", "hook", "Loaded hooks", { settings: "hooks", usage: "/hooks · Settings › Extensions" }),
  c("plugins", "Project", "puzzle", "Plugins and what they add", { settings: "plugins", usage: "/plugins · Settings › Extensions" }),
  c("debug", "Project", "file", "Save a bug report", { usage: "/debug · a folder with the conversation and settings, no keys" }),
  c("help", "Project", "help", "Keys and commands", { key: "Ctrl /", aliases: ["?"], how: "view", view: "help", usage: "/help" }),
  c("exit", "Project", "sign-out", "Quit Kyro Desktop", { key: "Ctrl Q", aliases: ["quit"], how: "quit", usage: "/exit · every session ends as it would" }),

  c("settings", "Settings", "settings", "All settings", { key: "Ctrl ,", aliases: ["config", "permissions"], how: "view", view: "settings", usage: "/settings" }),
  c("model", "Settings", "server", "Choose the model", { how: "options", usage: "/model [vision | sub] · the model of this session" }),
  c("mode", "Settings", "shield", "Ask, Auto or Bypass", { key: "Shift Tab", how: "options", usage: "/mode [ask | auto | bypass]", choices: ["ask", "auto", "bypass"] }),
  c("effort", "Settings", "options", "Reasoning effort for this session", { how: "options", usage: "/effort [level | default] · this session only" }),
  c("agents", "Settings", "agent", "Subagents at once", { how: "options", usage: "/agents [auto | 0-8]" }),
  c("ultracode", "Settings", "motion", "Extra passes, slower and smarter", { offered: true, usage: "/ultracode [on | off] · empty: turns it on or off" }),
  c("filter", "Settings", "filter", "The model's filter", { offered: true, aliases: ["filters"], usage: "/filter [on | off] · off: replies are uncensored" }),
  c("connect", "Settings", "cloud", "Servers and their state", { settings: "connect", usage: "/connect · Settings › Models and servers" }),
  c("hotkeys", "Settings", "keyboard", "Keyboard shortcuts", { aliases: ["keys"], how: "view", view: "keys", usage: "/hotkeys" }),
];

/** Commands the window never runs (the terminal's own). */
const terminalOnly = new Set(["terminal-setup", "quit", "keys"]);

const byName = new Map(catalogue.map((x) => [x.name, x]));

function groupOf(info: CommandInfo): Group {
  const g = info.group;
  if (g === "Work" || g === "Your commands" || g === "Skills" || g === "Session" || g === "Project" || g === "Settings") return g;
  if (info.name.startsWith("skill:")) return "Skills";
  return "Your commands";
}

/** The commands this session offers: the catalogue's, in its order and
 * words, then the session's own (your commands, skills, any the catalogue
 * does not know), each with what the session says about it. A command
 * marked `offered` (ultracode, filter) shows only when the session lists
 * it. With no commands part yet, the whole catalogue but those. */
export function mergeCommands(part: CommandInfo[] | undefined): Cmd[] {
  const seen = new Set<string>();
  const out: Cmd[] = [];
  const parts = new Map((part ?? []).map((p) => [p.name, p]));
  for (const base of catalogue) {
    const p = parts.get(base.name);
    if (base.offered && !p) continue;
    seen.add(base.name);
    out.push({
      ...base,
      aliases: [...new Set([...(base.aliases ?? []), ...(p?.aliases ?? [])])],
      choices: base.choices ?? p?.choices?.map((x) => x.value),
      waits: p ? p.while_working === "refused" : base.waits,
    });
  }
  for (const p of part ?? []) {
    if (seen.has(p.name) || terminalOnly.has(p.name)) continue;
    const group = groupOf(p);
    out.push({
      name: p.name,
      description: group === "Skills" ? skillLine(p) : p.description,
      group,
      icon: group === "Skills" ? "sparkle" : "command",
      aliases: p.aliases,
      choices: p.choices?.map((x) => x.value),
      waits: p.while_working === "refused",
      tag: tagOf(p),
      how: "engine",
      usage: `/${p.name} ${group === "Skills" ? "[message] · empty: use this skill as its instructions say" : "[what for] · empty: the conversation so far"}`,
    });
  }
  return out;
}

// The skills Kyro comes with (ext/builtin), in the desktop's words (design
// spec 8b: "/skill:create-skill Make a new skill (built in)"): the engine's
// descriptions are written for the model ("Create or change one of the
// user's own agents… Use when the user asks…").
const builtinSkills: Record<string, string> = {
  "create-skill": "Make a new skill",
  "create-command": "Make a new command",
  "create-agent": "Make a new agent",
  "create-guide": "Make a new guide",
  "create-plugin": "Make a new plugin",
  git: "Commits, pushes and pull requests in your words",
};

/** A skill's line for the user: the desktop's words for a built-in one,
 * else the first sentence of its description (the rest tells the model
 * when to use it). */
function skillLine(p: CommandInfo): string {
  const name = p.name.replace(/^skill:/, "");
  if (builtinSkills[name]) return builtinSkills[name];
  const d = p.description.trim();
  const end = d.search(/\.(\s|$)/);
  return end > 0 ? d.slice(0, end) : d;
}

function tagOf(p: CommandInfo): string | undefined {
  const t = (p as CommandInfo & { source?: string }).source;
  if (t) return t === "built-in" || t === "builtin" ? "built in" : t;
  if (p.name.startsWith("skill:") && builtinSkills[p.name.slice(6)]) return "built in";
  return undefined;
}

export function findCommand(list: Cmd[], name: string): Cmd | undefined {
  const n = name.toLowerCase();
  return list.find((x) => x.name === n) ?? list.find((x) => x.aliases?.includes(n));
}

/** The catalogue's entry for a name, whatever the session offers. */
export function catalogueCommand(name: string): Cmd | undefined {
  return byName.get(name);
}

/** A command matched against what was typed after "/": its rank (lower
 * first: exact name, name start, alias, name inside, description words),
 * the alias that matched, and the name's matched part. */
export interface Match {
  cmd: Cmd;
  rank: number;
  alias?: string;
  /** [from, to) of the name that matched (for the cyan letters). */
  hit?: [number, number];
}

export function matchCommands(list: Cmd[], typed: string): Match[] {
  const q = typed.trim().toLowerCase();
  const skills = q.startsWith("sk");
  const out: Match[] = [];
  for (const cmd of list) {
    if (cmd.group === "Skills" && !skills && q !== "") continue;
    if (q === "") {
      out.push({ cmd, rank: 0 });
      continue;
    }
    const name = cmd.name;
    if (name === q) out.push({ cmd, rank: 0, hit: [0, q.length] });
    else if (name.startsWith(q)) out.push({ cmd, rank: 1, hit: [0, q.length] });
    else {
      const alias = cmd.aliases?.find((a) => a.startsWith(q));
      if (alias) out.push({ cmd, rank: 2, alias });
      else if (name.includes(q)) {
        const i = name.indexOf(q);
        out.push({ cmd, rank: 3, hit: [i, i + q.length] });
      } else if (q.length > 2 && cmd.description.toLowerCase().includes(q)) out.push({ cmd, rank: 4 });
    }
  }
  out.sort((a, b) => a.rank - b.rank || groupOrder.indexOf(a.cmd.group) - groupOrder.indexOf(b.cmd.group));
  return out;
}

/** "/diff session" → {name: "diff", args: "session"}; undefined when the
 * text is not a command (it does not start with one "/"). */
export function parseSlash(text: string): { name: string; args: string } | undefined {
  const m = /^\/([^\s/]+)(?:\s+([\s\S]*))?$/.exec(text.trim());
  if (!m) return undefined;
  return { name: m[1].toLowerCase(), args: (m[2] ?? "").trim() };
}
