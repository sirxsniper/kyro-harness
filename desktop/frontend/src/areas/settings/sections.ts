// The settings page's sections, in the nav's order (spec 8j), each loaded
// when it comes near the screen; and what "Search settings" finds.

import type { Component } from "svelte";
import type { IconName } from "./icons";

export interface SectionInfo {
  id: string;
  title: string;
  line: string;
  icon: IconName;
  /** About how tall it is before it loads (keeps the scroll steady). */
  est: number;
  /** Kyro's own settings: they need a session. */
  engine: boolean;
  load: () => Promise<{ default: Component }>;
}

export const sections: SectionInfo[] = [
  {
    id: "models",
    title: "Models and servers",
    line: "The servers Kyro talks to, the models it uses for each job, and what each server offers.",
    icon: "server",
    est: 1100,
    engine: true,
    load: () => import("./sections/Models.svelte"),
  },
  {
    id: "behaviour",
    title: "Behaviour",
    line: "How a session starts and runs: thinking, compaction, formatting, plans, goals and the bench.",
    icon: "options",
    est: 900,
    engine: true,
    load: () => import("./sections/Behaviour.svelte"),
  },
  {
    id: "safety",
    title: "Permissions and safety",
    line: "What Kyro may do without asking, what it always asks, and what it never does.",
    icon: "shield",
    est: 1400,
    engine: true,
    load: () => import("./sections/Safety.svelte"),
  },
  {
    id: "remote",
    title: "Remote control",
    line: "Use a session from your phone, or any browser signed in to your Kyro account, through the Kyro console.",
    icon: "remote",
    est: 500,
    engine: true,
    load: () => import("./sections/Remote.svelte"),
  },
  {
    id: "extensions",
    title: "Extensions",
    line: "MCP servers, skills, plugins, hooks and your commands. Reload extensions picks up what changed on disk.",
    icon: "puzzle",
    est: 1500,
    engine: true,
    load: () => import("./sections/Extensions.svelte"),
  },
  {
    id: "instructions",
    title: "Instructions and memory",
    line: "Lines Kyro follows, yours and this project's, and what it remembers. Changes are picked up at your next message.",
    icon: "book",
    est: 700,
    engine: true,
    load: () => import("./sections/Instructions.svelte"),
  },
  {
    id: "appearance",
    title: "Appearance",
    line: "Colours, light or dark, motion, text size and pictures. Changes show at once.",
    icon: "theme",
    est: 900,
    engine: false,
    load: () => import("./sections/Appearance.svelte"),
  },
  {
    id: "alerts",
    title: "Alerts",
    line: "How Kyro Desktop gets your attention when it needs you or long work ends.",
    icon: "bell",
    est: 420,
    engine: false,
    load: () => import("./sections/Alerts.svelte"),
  },
  {
    id: "keyboard",
    title: "Keyboard",
    line: "Every shortcut. Change one, and Kyro Desktop records the next keys you press.",
    icon: "keyboard",
    est: 1500,
    engine: false,
    load: () => import("./sections/Keyboard.svelte"),
  },
  {
    id: "updates",
    title: "Updates and about",
    line: "This version, its updates, a check of this setup, and where Kyro Desktop keeps its files.",
    icon: "update",
    est: 900,
    engine: false,
    load: () => import("./sections/About.svelte"),
  },
];

/** What Search settings finds: a row's words and the section it is in. */
export const searchIndex: { label: string; section: string; words: string }[] = [
  ["Servers", "models", "server kyro console sign in key api address test add remove llama openai openrouter"],
  ["Add a server", "models", "connect new provider cloud open-source address"],
  ["Main model", "models", "model main conversation"],
  ["Subagent model", "models", "subagent helper explorer reviewer builder"],
  ["Vision model", "models", "vision pictures images"],
  ["Subagents at once", "models", "agents parallel helpers"],
  ["Reasoning effort", "models", "effort reasoning thinking level"],
  ["Context window", "models", "context window limit compact"],
  ["Ultracode", "models", "ultracode passes console"],
  ["Filters", "models", "filter uncensored console"],
  ["Wait for a silent server", "models", "timeout idle silent server"],
  ["Web search key (Exa)", "models", "exa web search fetch key"],
  ["On start", "behaviour", "start open reopen last session new"],
  ["Thinking", "behaviour", "thinking show collapsed full hidden"],
  ["Compact when idle", "behaviour", "compaction idle summarise"],
  ["Format after edits", "behaviour", "format formatter gofmt prettier black"],
  ["Your own formatters", "behaviour", "formatter command file type extension"],
  ["Review plans before approval", "behaviour", "plan review reviewer"],
  ["Goal turn limit", "behaviour", "goal turns automatic limit"],
  ["Open bench results in the browser", "behaviour", "bench browser results"],
  ["Browser for screenshots", "behaviour", "browser screenshot chrome edge brave chromium"],
  ["Codemode", "behaviour", "codemode experiments script tool"],
  ["Closing while Kyro works", "behaviour", "close quit window tray background"],
  ["End unseen idle sessions", "behaviour", "idle session minutes memory"],
  ["Editor", "behaviour", "editor open file vs code cursor"],
  ["Default mode", "safety", "mode ask auto bypass permission"],
  ["Permission rules", "safety", "rules allow ask deny permission"],
  ["Always asked", "safety", "every time guard bypass"],
  ["Trusted folders", "safety", "trust folder"],
  ["Disaster block in Bypass mode", "safety", "disaster bypass rm"],
  ["Sandbox", "safety", "sandbox folders write"],
  ["Reserved ports", "safety", "ports reserved"],
  ["Secrets", "safety", "secrets passwords snapshots"],
  ["Remote control", "remote", "remote phone qr share console"],
  ["MCP servers", "extensions", "mcp servers tools sign in"],
  ["Skills", "extensions", "skills"],
  ["Plugins", "extensions", "plugins add update remove"],
  ["Hooks", "extensions", "hooks events"],
  ["Your commands", "extensions", "commands slash"],
  ["Your instructions", "instructions", "instructions kyro.md agents.md"],
  ["Memory", "instructions", "memory notes remember"],
  ["Theme", "appearance", "theme palette kyro mono ember colours"],
  ["Light or dark", "appearance", "light dark system"],
  ["Motion", "appearance", "motion animation reduced"],
  ["Text size", "appearance", "font size text"],
  ["Pictures in the conversation", "appearance", "pictures images screenshots inline"],
  ["Picture size", "appearance", "pictures size small medium large"],
  ["Density", "appearance", "density compact comfortable"],
  ["Status bar command", "appearance", "status line bar command shell right"],
  ["Alerts", "alerts", "alerts notifications sound bell"],
  ["Notifications", "alerts", "notifications windows background"],
  ["Taskbar progress", "alerts", "taskbar progress button flash"],
  ["Keyboard shortcuts", "keyboard", "keys shortcuts keybindings"],
  ["Updates", "updates", "update version release install check github off automatic on their own tell me privacy"],
  ["Install a version", "updates", "install version older newer release"],
  ["Go back to the previous version", "updates", "previous version back rollback downgrade"],
  ["Check this setup", "updates", "doctor check setup report"],
  ["Save a bug report", "updates", "debug bug report"],
  ["Data folder", "updates", "data folder appdata"],
  ["Import from Kyro Code", "updates", "import kyro code"],
].map(([label, section, words]) => ({ label, section, words: (label + " " + words).toLowerCase() }));
