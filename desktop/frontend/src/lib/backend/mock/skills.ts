// The mock's skills and memory, answering as the core's program does
// (cmd/kyro/desktop_setup.go deskSkill, deskMemory): kyro skill's add asks
// first (one question with its preview, a collection's pick list, a plugin
// with programs offering them off), each question with an id that its
// answer must carry back (asked, picksFor: CONTRACT.md 4b), and a question
// whose source changed is asked again with the engine's warning; memory is
// a store kept here (yours, this project's, other projects', the machines,
// the switches). The session's desktop.extensions and desktop.memory read
// the same store (scenarios/commands.ts), so a note added in a conversation
// shows in Settings › Memory.
//
// "skills state <full|empty|slow|error>" and "memory state <…>" in a mock
// session (scenarios/settings.ts) set what the next list gives: everything,
// nothing, an answer that never comes (the sections' loading look), or a
// failure.

import type {
  Backend,
  MemoryHost,
  MemoryNote,
  MemoryRequest,
  MemoryResult,
  MemorySettings,
  SetupAsk,
  SetupLine,
  SetupResult,
  SkillBundle,
  SkillHarness,
  SkillList,
  SkillRequest,
  SkillRow,
} from "../../contract";

export type MockLook = "full" | "empty" | "slow" | "error";
/** What the next skillList and memory list give. */
export const mockLook: { skills: MockLook; memory: MockLook } = { skills: "full", memory: "full" };

const home = "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop";
const code = "C:\\Users\\you\\.kyro";
const now = Date.now();
const hour = 3_600_000;
const day = 24 * hour;
const said = (level: string, text: string): SetupLine => ({ level, text });
/** The engine's line when what a question shows changed since it was answered. */
export const changedLine = "What this would install changed since you were asked: look at it again.";

// ---- skills

interface Store {
  skills: SkillRow[];
  bundles: SkillBundle[];
  found: SkillHarness[];
  folders: { dir: string; count: number }[];
}

const row = (name: string, description: string, source: string, more: Partial<SkillRow> = {}): SkillRow => ({
  name,
  description,
  source,
  bundle: "",
  origin: "kyro",
  from: "",
  state: "on",
  hidden: false,
  dir: "",
  ...more,
});

function fresh(): Store {
  const pl = (b: string) => code + "\\plugins\\" + b;
  return {
    skills: [
      row("frontend-design", "Distinctive, production-grade pages. Use when building web components or pages.", "built-in"),
      row("create-skill", "Write a new skill: its SKILL.md, when to use it, its files. Skills are guidance, never scripts.", "built-in"),
      row("pdf", "Use this skill whenever the user wants to do anything with PDF files: read, fill forms, merge, split, OCR.", "plugin pdf", {
        bundle: "pdf", origin: "anthropic", from: "https://github.com/anthropics/skills/tree/main/skills/pdf", dir: pl("pdf") + "\\skills\\pdf",
      }),
      row("docx", "Create, read and edit Word documents (.docx): tracked changes, comments, templates.", "plugin anthropic-skills", {
        bundle: "anthropic-skills", origin: "anthropic", from: "https://github.com/anthropics/skills", dir: pl("anthropic-skills") + "\\skills\\docx",
      }),
      row("xlsx", "Spreadsheets: open, edit, compute formulas, chart, clean messy data.", "plugin anthropic-skills", {
        bundle: "anthropic-skills", origin: "anthropic", from: "https://github.com/anthropics/skills", state: "off", dir: pl("anthropic-skills") + "\\skills\\xlsx",
      }),
      row("writing-rules", "Write hookify rules that warn or block risky edits. Use when asked to guard a file or a command.", "plugin hookify", {
        bundle: "hookify", origin: "claude", from: "https://github.com/anthropics/claude-code/tree/main/plugins/hookify", dir: pl("hookify") + "\\skills\\writing-rules",
      }),
      row("brave-search", "Search the web with Brave's API. Mentions BRAVE_API_KEY.", "plugin pi-skills", {
        bundle: "pi-skills", origin: "pi", from: "git:github.com/badlogic/pi-skills", offInCode: true, dir: pl("pi-skills") + "\\skills\\brave-search",
      }),
      row("changelog-entry", "Write a changelog entry. Use when asked for one.", "plugin git-tools", { bundle: "git-tools", dir: home + "\\plugins\\git-tools\\skills\\changelog-entry" }),
      row("deploy-console", "How the console is deployed: build, push to its container, reload.", "user", { dir: code + "\\skills\\deploy-console" }),
      row("release", "Cut a release: tag, notes, the checks. Only when you start it.", "user", { state: "user-only", dir: code + "\\skills\\release" }),
      row("php-console", "How the console's PHP pages are laid out.", "project", { dir: "D:\\Projects\\kyro-console\\.kyro\\skills\\php-console" }),
      row("webapp-testing", "Test a local web app with Playwright: screenshots, logs, clicks.", "other (C:\\Users\\you\\.claude\\skills)", {
        origin: "other", dir: "C:\\Users\\you\\.claude\\skills\\webapp-testing",
      }),
    ],
    bundles: [
      { name: "pdf", scope: "shared", from: "https://github.com/anthropics/skills/tree/main/skills/pdf", commit: "719bc4d", format: "skill", harness: "anthropic", state: "on", programsOn: false, runsPrograms: false, skills: ["pdf"] },
      { name: "anthropic-skills", scope: "shared", from: "https://github.com/anthropics/skills", commit: "719bc4d", format: "skill-collection", harness: "anthropic", state: "on", programsOn: false, runsPrograms: false, skills: ["docx", "xlsx"] },
      {
        name: "hookify", scope: "shared", from: "https://github.com/anthropics/claude-code/tree/main/plugins/hookify", commit: "3c1d9e2", format: "claude-plugin", harness: "",
        state: "on", programsOn: false, runsPrograms: true, skills: ["writing-rules"],
      },
      { name: "pi-skills", scope: "shared", from: "git:github.com/badlogic/pi-skills", commit: "a41f0c7", format: "pi-package", harness: "pi", state: "on", programsOn: false, runsPrograms: false, skills: ["brave-search"] },
      // a plugin added in Extensions (format ""): Extensions' own remove takes it away (kyro skill refuses it)
      { name: "git-tools", scope: "user", from: "", commit: "", format: "", harness: "", state: "on", programsOn: false, runsPrograms: false, skills: ["changelog-entry"] },
    ],
    found: [
      {
        id: "claude", title: "Claude Code", folders: ["C:\\Users\\you\\.claude\\skills"], count: 3, skills: ["webapp-testing", "mcp-builder", "canvas-design"],
        descriptions: ["Test a local web app with Playwright: screenshots, logs, clicks.", "Build an MCP server: tools, resources, prompts.", "Posters and art in .png and .pdf, with design philosophy."],
      },
      { id: "pi", title: "pi", folders: ["C:\\Users\\you\\.pi\\agent\\skills"], count: 2, skills: ["brave-search", "anti-slop-repo"], descriptions: ["Search the web with Brave's API.", "Keep a repository free of AI slop."] },
      {
        id: "dsh", title: "DeepSeek Harness", folders: [], count: 0, skills: [], descriptions: [],
        // the core's words (internal/skillimport/harness.go Local)
        note: "No DeepSeek Harness skills on this computer (it may run on another machine): give its skills' git link, or copy their folder here",
      },
    ],
    folders: [{ dir: "C:\\Users\\you\\.claude\\skills", count: 1 }],
  };
}

let store = fresh();
/** Back to the mock's first skills and notes (tests). */
export function resetMockSkills(): void {
  store = fresh();
  updated.clear();
  notes = freshNotes();
  hosts = freshHosts();
  settings = freshSettings();
  mockLook.skills = mockLook.memory = "full";
}

/** A plugin removed through Extensions' remove (the backend's plugin): its bundle and skills go from the list too. */
export function forgetPlugin(name: string): void {
  store.bundles = store.bundles.filter((b) => b.name !== name || b.format);
  store.skills = store.skills.filter((s) => s.bundle !== name || store.bundles.some((b) => b.name === name));
}

/** The skills as a session's desktop.extensions lists them. */
export function extensionSkills() {
  return store.skills.map((s) => ({ name: s.name, description: s.description, source: s.source, dir: s.dir, state: s.state as "on" | "off" | "user-only", bundle: s.bundle, origin: s.origin, from: s.from, hidden: s.hidden }));
}

function promptBytes(): number {
  return store.skills.filter((s) => s.state === "on").reduce((n, s) => n + 40 + s.name.length + s.description.length * 12, 1800);
}

/** One question as the core asks it, with its id (what it shows, and a turn when its source "moved"). */
function asking(lines: SetupLine[], ask: SetupAsk): SetupResult {
  return { done: false, lines, ask };
}

/** The answer a request carries for the question with this id: as the core's deskAsker, an answer counts only for its
 * question; one given for another (the source changed) is a "changed". */
function answerFor(req: SkillRequest, at: number, id: string): { v?: number; changed: boolean } {
  if (!req.yes) return { changed: false };
  const asked = req.asked ?? [];
  const answers = req.answers?.length ? req.answers : [req.answer ?? 0];
  if (at >= answers.length) return { changed: false };
  if (at >= asked.length || asked[at] !== id) return { changed: at < asked.length };
  return { v: answers[at], changed: false };
}

// a source that "moves" (its id changes once after a first answer): the mock's way to show "changed"
const moved = new Set<string>();
// the imports brought up to date (Check for updates finds nothing new in them again)
const updated = new Set<string>();

const collection = [
  { label: "docx", detail: "Create, read and edit Word documents (.docx)." },
  { label: "pptx", detail: "Make and edit slide decks (.pptx)." },
  { label: "xlsx", detail: "Spreadsheets: formulas, charts, messy data." },
  { label: "webapp-testing", detail: "Test a local web app with Playwright." },
  { label: "mcp-builder", detail: "Build an MCP server: tools, resources, prompts." },
];

function short(src: string): string {
  return src.replace(/^https?:\/\//, "").replace(/\.git$/, "").replace(/\/tree\/[^/]+\/?/, " · ");
}

function nameOf(src: string): string {
  const h = /^(claude|pi|dsh|agents|codex|kyro|desktop):(.+)$/.exec(src);
  if (h) return h[1] + "-" + h[2];
  return (src.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || "skill").replace(/\.git$/, "").toLowerCase();
}

function addSkills(bundle: string, src: string, names: string[], origin: string, format: string, runs = false, programsOn = false, project = false) {
  store.bundles = [
    ...store.bundles.filter((b) => b.name !== bundle),
    { name: bundle, scope: project ? "project" : "shared", from: src, commit: "719bc4d", format, harness: origin, state: "on", programsOn, runsPrograms: runs, skills: names },
  ];
  for (const n of names) {
    const was = store.skills.find((s) => s.name === n);
    const desc = collection.find((c) => c.label === n)?.detail ?? `The ${n} skill, from ${short(src)}.`;
    // a skill there already keeps its switch
    const made = row(n, desc, "plugin " + bundle, { bundle, origin, from: src, state: was?.state ?? "on", dir: code + "\\plugins\\" + bundle + "\\skills\\" + n });
    store.skills = was ? store.skills.map((s) => (s === was ? made : s)) : [...store.skills, made];
  }
}

async function skill(req: SkillRequest): Promise<SetupResult> {
  const src = (req.source ?? "").trim();
  const name = (req.name ?? "").trim();
  switch (req.action) {
    case "add": {
      if (!src) throw new Error("give a link, a folder or another app's skill to add");
      if (!/[\\/:]/.test(src) || /\s/.test(src)) {
        throw new Error(`Kyro cannot tell what "${src}" is. Give a GitHub or GitLab link, a git address (https), a .zip or .skill file or link, npm:<package>, a folder, or claude:, pi: or dsh: and a name.`);
      }
      if (/^http:\/\//i.test(src)) throw new Error("Kyro fetches only over https: use https://… instead of http://.");
      if (/missing|nothing-here/i.test(src)) throw new Error(`Nothing found at ${src}: check the link, the branch (REF) and the folder (PATH).`);
      const looking = said("info", "Looking at " + short(src) + " …");
      const bundle = nameOf(src);
      // a whole collection: its pick list first (the core's "All / Choose / No" goes straight to it)
      if (/anthropics\/skills\/?$|anthropics\/skills\.git$|[\\/]collection$/i.test(src)) {
        const pickID = "m-pick:" + src;
        if (!(req.yes && req.picks && req.picksFor === pickID)) {
          const lines = [looking];
          if (req.yes && req.picksFor && req.picksFor !== pickID) lines.push(said("warn", changedLine));
          // the pick list is the install question for skills (instructions only): where they are from, what each carries
          return asking(lines, {
            title: "Which of " + short(src) + "?",
            detail: [
              `From ${short(src)} (main, 719bc4d, 22 Dec 2026)`,
              `Into ${code}\\plugins (yours, every project)`,
              "The skills you tick are installed at once: they add instructions only, and nothing in them runs by itself (a script runs only when the model runs it, with your usual approval).",
            ].join("\n"),
            options: ["Install", "No"],
            multi: true,
            items: collection.map((c) => ({ ...c, detail: c.label === "xlsx" ? c.detail + " · has scripts/ (2 files)" : c.detail, on: false })),
            id: pickID,
          });
        }
        const picked = req.picks.filter((i) => i >= 0 && i < collection.length).map((i) => collection[i].label);
        if (!picked.length) return { done: true, lines: [looking, said("info", "Nothing changed.")] };
        addSkills("anthropic-skills", src, [...new Set([...(store.bundles.find((b) => b.name === "anthropic-skills")?.skills ?? []), ...picked])], "anthropic", "skill-collection");
        return {
          done: true,
          reload: true,
          lines: [looking, said("ok", `Installed ${picked.join(", ")} (from ${short(src)}, 719bc4d). New conversations list them; this one can load them now.`)],
        };
      }
      if (store.bundles.some((b) => b.name === bundle)) {
        return { done: true, lines: [looking, said("ok", `${bundle} is already installed, nothing new.`)] };
      }
      const programs = /hookify|with-hooks|plugin/i.test(src);
      // a "moving" source changes once its question was answered (a commit pushed meanwhile): the core asks again, saying so
      if (/moving/.test(src) && req.yes && (req.asked?.length ?? 0) > 0) moved.add(src);
      const id = "m-install:" + src + (moved.has(src) ? "#2" : "#1");
      const a = answerFor(req, 0, id);
      if (a.v === undefined) {
        const lines = [looking];
        if (a.changed) lines.push(said("warn", changedLine));
        const detail = [
          `Install "${bundle}" from ${short(src)} (main, 719bc4d, 22 Dec 2026)`,
          `  into ${code}\\plugins\\${bundle} (${req.project ? "this project" : "yours, every project"})`,
          `  Skill ${bundle}: The ${bundle} skill, from ${short(src)}.`,
          ...(programs ? ["  Hooks (1): pre_tool Write|Edit: python3 ${CLAUDE_PLUGIN_ROOT}/hooks/pretooluse.py", "  MCP servers: none"] : ["    Has scripts/ (3 files): they run only when the model runs them, with your usual approval."]),
          "  Kept as it is: Agent Skills format. Not imported: nothing.",
          programs
            ? "Its hooks and MCP servers run programs on this computer. They stay off unless you choose 'Install with them on'."
            : "It adds instructions only; nothing in it runs by itself.",
        ].join("\n");
        return asking(lines, {
          title: "Install it?",
          detail,
          options: programs ? ["Install, programs off", "Install with them on", "No"] : ["Install", "No"],
          id,
        });
      }
      const opts = programs ? 3 : 2;
      if (a.v < 0 || a.v >= opts - 1) return { done: true, lines: [looking, said("info", "Nothing changed.")] };
      const on = programs && a.v === 1;
      addSkills(bundle, src, [bundle], programs ? "claude" : /anthropics/.test(src) ? "anthropic" : "agents", programs ? "claude-plugin" : "skill", programs, on, req.project);
      return {
        done: true,
        reload: true,
        lines: [
          looking,
          said("ok", `Installed ${bundle} (from ${short(src)}, 719bc4d). New conversations list it; a running one can load it now.${programs ? (on ? " Its hooks and MCP servers are on." : " Its hooks and MCP servers are off: Turn on… in its row turns them on.") : ""}`),
        ],
      };
    }
    case "update": {
      const b = store.bundles.find((x) => x.name === name);
      if (name && !b) throw new Error(`no import called ${name}`);
      if (!name) {
        // Check for updates: the imports with updates in one list, as the core's "Update which?"
        const ready = store.bundles.filter((x) => x.format && (x.name === "anthropic-skills" || x.name === "pi-skills") && !updated.has(x.name));
        const rest = store.bundles.filter((x) => x.format && !ready.includes(x)).map((x) => said("ok", `${x.name} is up to date.`));
        if (!ready.length) return { done: true, reload: false, lines: rest };
        const listID = "m-updates:" + ready.map((x) => x.name).join(",");
        if (!(req.yes && req.picks && req.picksFor === listID)) {
          return asking(rest, {
            title: "Update which?",
            detail: ready
              .map((x) => (x.name === "anthropic-skills" ? "anthropic-skills  719bc4d → 9f2c1e0\n    changed  skills/docx/SKILL.md\n    changed  skills/docx/scripts/unpack.py" : "pi-skills  a41f0c7 → c03e5d1\n    changed  skills/brave-search/SKILL.md"))
              .join("\n"),
            options: ["Update", "No"],
            multi: true,
            items: ready.map((x) => ({ label: x.name, detail: x.name === "anthropic-skills" ? "719bc4d → 9f2c1e0" : "a41f0c7 → c03e5d1", on: false })),
            id: listID,
          });
        }
        const picked = req.picks.filter((i) => i >= 0 && i < ready.length).map((i) => ready[i]);
        for (const x of picked) {
          x.commit = x.name === "anthropic-skills" ? "9f2c1e0" : "c03e5d1";
          updated.add(x.name);
        }
        return { done: true, reload: picked.length > 0, lines: [...rest, ...picked.map((x) => said("ok", `Updated ${x.name} (${x.name === "anthropic-skills" ? "719bc4d → 9f2c1e0" : "a41f0c7 → c03e5d1"}). New conversations use it.`))] };
      }
      if (!b || b.name !== "anthropic-skills" || updated.has(b.name)) return { done: true, reload: false, lines: [said("ok", name + " is up to date.")] };
      const id = "m-update:" + b.name;
      const a = answerFor(req, 0, id);
      if (a.v === undefined) {
        return asking([said("info", "Looking at github.com/anthropics/skills (main) …")], {
          title: "Update anthropic-skills?",
          detail: "719bc4d → 9f2c1e0 (27 Dec 2026)\n  Changed: skills/docx/SKILL.md, skills/docx/scripts/unpack.py\n  docx: its description changed.\nIt adds instructions only; nothing in it runs by itself.",
          options: ["Update", "No"],
          id,
        });
      }
      if (a.v !== 0) return { done: true, lines: [said("info", "Nothing changed.")] };
      b.commit = "9f2c1e0";
      updated.add(b.name);
      return { done: true, reload: true, lines: [said("ok", "Updated anthropic-skills (719bc4d → 9f2c1e0). New conversations use it.")] };
    }
    case "remove":
    case "rollback": {
      const b =
        store.bundles.find((x) => x.name === name && (!req.scope || x.scope === req.scope)) ?? store.bundles.find((x) => x.skills.includes(name) && (!req.scope || x.scope === req.scope));
      if (!b) throw new Error(`no skill or import called ${name}`);
      if (!b.format) throw new Error(`${b.name} was not added from a link or another app: remove it in Settings › Extensions › Plugins`);
      const at = b.scope === "shared" ? code : b.scope === "project" ? "D:\\Projects\\kyro-console\\.kyro" : home;
      const whole = b.name === name || b.skills.length === 1;
      const id = `m-${req.action}:${name}`;
      const a = answerFor(req, 0, id);
      if (a.v === undefined) {
        if (req.action === "rollback") {
          return asking([], { title: `Go back to the version of ${b.name} before its last update?`, detail: `${b.commit} → 719bc4d`, options: ["Go back", "No"], id });
        }
        return asking(
          [],
          whole
            ? { title: `Remove ${b.name}?`, detail: `${at}\\plugins\\${b.name} is deleted.`, options: ["Remove it", "No"], id }
            : { title: `Remove ${name}?`, detail: `${at}\\plugins\\${b.name}\\skills\\${name}`, options: [`Remove only ${name}`, `Remove the whole bundle ${b.name}`, "No"], id },
        );
      }
      if (a.v < 0 || a.v >= (whole || req.action === "rollback" ? 1 : 2)) return { done: true, lines: [said("info", "Nothing changed.")] };
      if (req.action === "rollback") return { done: true, reload: true, lines: [said("ok", `Rolled back ${b.name}. New conversations use the change.`)] };
      if (!whole && a.v === 0) {
        b.skills = b.skills.filter((s) => s !== name);
        store.skills = store.skills.filter((s) => s.name !== name);
      } else {
        store.bundles = store.bundles.filter((x) => x !== b);
        store.skills = store.skills.filter((s) => s.bundle !== b.name);
      }
      return { done: true, reload: true, lines: [said("ok", `Removed ${whole || a.v === 1 ? b.name : name}. New conversations use the change.`)] };
    }
    case "on":
    case "off": {
      const on = req.action === "on";
      const b = store.bundles.find((x) => x.name.toLowerCase() === name.toLowerCase());
      const s = store.skills.find((x) => x.name.toLowerCase() === name.toLowerCase());
      if (req.bundle || (!s && b)) {
        if (!b) throw new Error(`no import called ${name} (kyro skill list shows them)`);
        b.state = on ? "on" : "off";
        return { done: true, reload: true, lines: [said("ok", `Turned the bundle ${b.name} ${req.action} (its skills, commands and agents). New conversations use the change.`)] };
      }
      if (!s) throw new Error(`no skill or import called ${name}`);
      if (s.state === "user-only" && on) return { done: true, lines: [said("info", `The skill ${s.name} is already on.`)] };
      s.state = on ? (s.name === "release" ? "user-only" : "on") : "off";
      return { done: true, reload: true, lines: [said("ok", `Turned the skill ${s.name} ${req.action}. New conversations ${on ? "list it" : "leave it out"}.`)] };
    }
    case "programs_on":
    case "programs_off": {
      const b = store.bundles.find((x) => x.name === name && (!req.scope || x.scope === req.scope));
      if (!b) throw new Error(`no import called ${name}`);
      if (!b.format) throw new Error(`${name} was not added from a link or another app: its hooks and MCP servers are its own, and run while it is on`);
      const on = req.action === "programs_on";
      if (on) {
        const id = "m-programs:" + name;
        const a = answerFor(req, 0, id);
        if (a.v === undefined) {
          return asking([], {
            title: `Let ${name}'s hooks and MCP servers run?`,
            detail: "Hooks:\n  pre_tool Write|Edit: python3 ${CLAUDE_PLUGIN_ROOT}/hooks/pretooluse.py\n  stop: python3 ${CLAUDE_PLUGIN_ROOT}/hooks/stop.py\nMCP servers: none\nThey run on this computer with your permissions whenever Kyro starts or uses a tool.",
            options: ["Turn them on", "No"],
            id,
          });
        }
        if (a.v !== 0) return { done: true, lines: [said("info", "Nothing changed.")] };
      }
      b.programsOn = on;
      return { done: true, reload: true, lines: [said("ok", `${name}'s hooks and MCP servers are ${on ? "on: they start" : "off: they stop"} when the session reloads its extensions.`)] };
    }
    case "link":
    case "unlink": {
      const target = src || name;
      // an app's name means its skills folders (Kyro Code's: its skills folder), as the core's linkFolders
      const dir = target === "kyro" ? code + "\\skills" : /^(claude|pi|dsh|agents|codex)$/.test(target) ? (store.found.find((f) => f.id === target)?.folders[0] ?? "") : target;
      if (!dir) return { done: true, lines: [said("info", "Nothing changed.")] };
      if (req.action === "unlink") {
        store.folders = store.folders.filter((f) => f.dir !== dir);
        store.skills = store.skills.filter((s) => s.source !== `other (${dir})`);
        return { done: true, reload: true, lines: [said("ok", `Kyro no longer reads ${dir}.`)] };
      }
      const id = "m-link:" + dir;
      const a = answerFor(req, 0, id);
      if (a.v === undefined) return asking([], { title: "Use these skills folders?", detail: `${dir} (read in place: Kyro copies nothing, and they change when the other tool changes them)`, options: ["Use them", "No"], id });
      if (a.v !== 0) return { done: true, lines: [said("info", "Nothing changed.")] };
      if (!store.folders.some((f) => f.dir === dir)) store.folders = [...store.folders, { dir, count: 2 }];
      return { done: true, reload: true, lines: [said("ok", `Kyro reads the skills in ${dir} in place.`)] };
    }
  }
  throw new Error(`unknown skill action "${req.action}"`);
}

const never = <T>() => new Promise<T>(() => undefined);

async function skillList(): Promise<SkillList> {
  if (mockLook.skills === "slow") return never();
  if (mockLook.skills === "error") throw new Error("the engine could not answer: the session core is missing (C:\\mock\\kyro-desktop-core.exe): reinstall Kyro Desktop");
  if (mockLook.skills === "empty") return { skills: [], bundles: [], found: [], folders: [], promptBytes: 0, promptBudget: 32768 };
  const copy = <T>(v: T): T => JSON.parse(JSON.stringify(v));
  const skills = copy(store.skills);
  // a bundle turned off: its skills are listed off
  for (const b of store.bundles) if (b.state === "off") for (const s of skills) if (s.bundle === b.name) s.state = "off";
  // not sharing with Kyro Code (Settings › Memory): its imports (the shared bundles) are left out, and the list says how many
  if (!settings.shared && settings.sharedAvailable) {
    const left = store.bundles.filter((b) => b.scope === "shared").map((b) => b.name);
    return {
      skills: skills.filter((s) => !left.includes(s.bundle)), bundles: copy(store.bundles.filter((b) => !left.includes(b.name))), found: copy(store.found), folders: copy(store.folders),
      promptBytes: promptBytes(), promptBudget: 32768, unshared: left.length,
    };
  }
  return { skills, bundles: copy(store.bundles), found: copy(store.found), folders: copy(store.folders), promptBytes: promptBytes(), promptBudget: 32768 };
}

// ---- memory

let settings: MemorySettings = freshSettings();
function freshSettings(): MemorySettings {
  return { on: true, auto: true, shared: true, sharedAvailable: true, where: code + "\\memory" };
}

const console_ = "D:\\Projects\\kyro-console";
/** Notes by where they are: "user", or a project's folder. */
let notes: (MemoryNote & { at: string })[] = freshNotes();
function freshNotes() {
  const n = (at: string, id: string, kind: string, subject: string, text: string, ago: number, more: Partial<MemoryNote> = {}): MemoryNote & { at: string } => ({
    at,
    id: (at === "user" ? "u-" : "p-") + id,
    scope: at === "user" ? "user" : "project",
    project: at === "user" ? "" : at.split("\\").pop()!.toLowerCase() + "-1a2b3c4d",
    kind,
    subject,
    hosts: [],
    tags: [],
    text,
    source: "model",
    saved: now - ago,
    updated: 0,
    ...more,
  });
  return [
    n("user", "20261228-121500", "host", "ct132 charades", "The charades page runs in LXC CT 132 (192.0.2.50) on the Proxmox host 192.0.2.4; deploy with deploy/deploy.sh (pct push, then an nginx reload).", 26 * hour, {
      hosts: ["192.0.2.4", "ct132", "charades"], tags: ["deploy", "nginx"], updated: now - 2 * hour, previous: "The charades page runs in CT 132 on the Proxmox host.",
    }),
    n("user", "20261220-101500", "user", "home lab", "Daniel runs a home lab: a Proxmox host (pve, 192.0.2.4), a NAS and a Raspberry Pi for DNS (192.0.2.2).", 8 * day, { source: "user", hosts: ["192.0.2.4", "192.0.2.2"] }),
    n("user", "20261211-090000", "reference", "console logs", "The console's own logs are in /var/log/kyro-console inside its container.", 17 * day, { source: "auto" }),
    n(console_, "20261226-091500", "decision", "theme choice", "The theme choice is saved on the member's profile, not only in the browser.", 2 * day),
    n(console_, "20261220-101501", "command", "dev server", "Use php -S localhost:8123 for the dev server; 8080 is reserved.", 8 * day, { source: "user" }),
    n("D:\\Projects\\poll-app", "20261215-160000", "project", "votes", "The poll app keeps its votes in SQLite at data/polls.db.", 13 * day),
  ];
}

/** The machines as the store keeps them: every visit (a list sends its newest few, with how many there are). */
let hosts: Omit<MemoryHost, "activities">[] = freshHosts();
function freshHosts(): Omit<MemoryHost, "activities">[] {
  return [
    {
      key: "192.0.2.4#ct132", label: "192.0.2.4 CT 132 (root)", address: "192.0.2.4", ct: "132", via: "192.0.2.4", users: ["root"], aliases: ["CT 132", "charades"],
      projects: ["D:\\Projects\\charades"], first: now - 5 * day, last: now - 2 * hour,
      activity: [
        { at: now - 2 * hour, project: "D:\\Projects\\charades", session: "2026-12-28T10-02-11", commands: ["pct push 132 dist/index.html /var/www/html/index.html", "pct exec 132 -- systemctl reload nginx"], ok: true },
        { at: now - 26 * hour, project: "D:\\Projects\\charades", session: "2026-12-27T09-40-00", commands: ["pct exec 132 -- nginx -t"], ok: false },
      ],
    },
    {
      key: "192.0.2.4", label: "192.0.2.4 (root) · pve", address: "192.0.2.4", ct: "", via: "", users: ["root"], aliases: ["pve"], projects: ["D:\\Projects\\charades", console_],
      first: now - 20 * day, last: now - 26 * hour,
      activity: [{ at: now - 26 * hour, project: console_, session: "2026-12-27T08-12-40", commands: ["ssh root@192.0.2.4 'pct list'"], ok: true }],
    },
    {
      key: "192.0.2.2", label: "pi@192.0.2.2", address: "192.0.2.2", ct: "", via: "", users: ["pi"], aliases: [], projects: [console_], first: now - 9 * day, last: now - 9 * day,
      activity: [{ at: now - 9 * day, project: console_, session: "2026-12-19T21-00-03", commands: ["ssh pi@192.0.2.2 'docker ps'"], ok: true }],
    },
  ];
}

/** The design's most: 2,000 notes (yours and this project's) and 200 machines with 30 visits each ("memory state many"). */
export function manyMemory(): void {
  const kinds = ["note", "decision", "command", "reference", "project", "host"];
  notes = Array.from({ length: 2000 }, (_, i) => ({
    at: i % 2 ? "user" : console_, id: (i % 2 ? "u-" : "p-") + "20261101-" + String(100000 + i), scope: i % 2 ? "user" : "project", project: i % 2 ? "" : "kyro-console-1a2b3c4d",
    kind: kinds[i % kinds.length], subject: `service ${i}`, hosts: [], tags: [], text: `Service ${i} listens on port ${3000 + i} behind nginx on 192.0.2.${i % 250}.`,
    source: "auto", saved: now - i * hour, updated: 0,
  }));
  hosts = Array.from({ length: 200 }, (_, i) => ({
    key: `192.0.2.${i}`, label: `root@192.0.2.${i}`, address: `192.0.2.${i}`, ct: "", via: "", users: ["root"], aliases: [], projects: [console_], first: now - 60 * day, last: now - i * hour,
    activity: Array.from({ length: 30 }, (_, v) => ({ at: now - i * hour - v * day, project: console_, session: `2026-11-${String(1 + (v % 28)).padStart(2, "0")}T10-00-00`, commands: [`systemctl status app${v}`], ok: v % 7 !== 0 })),
  }));
  memVersion++;
}

/** Changes with every change of memory's (the stamp a list and stamp give). */
let memVersion = 0;

/** How many visits of a machine a list sends (the core's hostVisits). */
const hostVisits = 3;

const where = (folder?: string) => (folder && folder.trim() ? folder : "");
const plain = (n: MemoryNote & { at: string }, folder: string): MemoryNote => {
  const { at, ...rest } = n;
  return at !== "user" && at !== folder ? { ...rest, folder: at, readOnly: true } : at !== "user" ? { ...rest, folder: at } : rest;
};

/** A search's words as the store compares them ("CT 132", "LXC 132" and "ct132" alike). */
const norm = (s: string) => s.toLowerCase().replace(/\b(?:ct|lxc|vm|container)\s*(\d+)/g, "ct$1");

function find(id: string, folder: string) {
  const n = notes.find((x) => x.id === id || x.id === "p-" + id);
  if (!n) throw new Error(`there is no memory note "${id}"`);
  if (n.at !== "user" && n.at !== folder) throw new Error("that note is another project's: change it from that project");
  return n;
}

function guard(text: string) {
  if (/\b(password|passwd|pwd|token|api[_-]?key|secret)\b\s*[:=]?\s*\S{6,}/i.test(text) || /\bsk-[A-Za-z0-9]{12,}/.test(text)) {
    throw new Error("this looks like it holds a password, key or token, and memory never keeps those; save how to get in instead (for example: key login as root)");
  }
  if (text.length > 600) throw new Error("a memory note holds one fact in at most 600 characters: split it into notes of their own");
}

async function memory(req: MemoryRequest): Promise<MemoryResult> {
  const listing = ["list", "get_settings", "hosts", "search", "stamp"].includes(req.action);
  if (listing && mockLook.memory === "slow") return never();
  if (listing && mockLook.memory === "error") throw new Error("the memory folder could not be read: C:\\Users\\you\\.kyro\\memory is not there and could not be made");
  const folder = where(req.folder);
  let line = "";
  const scope = req.scope ?? "";
  switch (req.action) {
    case "stamp":
      // as the core's: nothing read or counted
      return { notes: [], hosts: [], settings: { ...settings }, counts: { yours: 0, project: 0, machines: 0 }, stamp: `v${memVersion} ${settings.where}` };
    case "list":
    case "get_settings":
    case "hosts":
    case "search":
      break;
    case "add": {
      const text = (req.text ?? "").trim();
      if (!text) throw new Error("give the note's text");
      guard(text);
      const user = scope === "user" || !folder;
      const id = new Date().toISOString().replace(/[-:]/g, "").replace("T", "-").slice(0, 15);
      notes = [
        {
          at: user ? "user" : folder, id: (user ? "u-" : "p-") + id, scope: user ? "user" : "project", project: user ? "" : (folder.split("\\").pop() ?? "").toLowerCase() + "-1a2b3c4d",
          kind: req.kind || (user ? "user" : "project"), subject: req.subject ?? "", hosts: req.hosts ?? [], tags: [], text, source: "user", saved: Date.now(), updated: 0,
        },
        ...notes,
      ];
      line = "Memory saved: " + text;
      break;
    }
    case "change": {
      const n = find(req.id ?? "", folder);
      if (req.text !== undefined) {
        guard(req.text);
        if (req.text.trim() !== n.text) n.previous = n.text;
        n.text = req.text.trim();
      }
      if (req.subject !== undefined) n.subject = req.subject;
      if (req.kind !== undefined) n.kind = req.kind;
      if (req.hosts !== undefined) n.hosts = req.hosts;
      n.updated = Date.now();
      line = "Memory changed: " + n.text;
      break;
    }
    case "move": {
      const n = find(req.id ?? "", folder);
      if (scope !== "user" && scope !== "project") throw new Error("move a note to user (yours) or project (this project's)");
      if (scope === "project" && !folder) throw new Error("a project's note needs the project's folder");
      n.at = scope === "user" ? "user" : folder;
      n.scope = scope;
      n.id = (scope === "user" ? "u-" : "p-") + n.id.replace(/^[up]-/, "");
      line = "Memory moved to " + (scope === "user" ? "yours (every project)" : "this project's") + ": " + n.text;
      break;
    }
    case "undo": {
      const n = find(req.id ?? "", folder);
      if (!n.previous) throw new Error("that note has no earlier text to go back to");
      // as the core's store: the text undone is kept as previous (Undo again goes back to it)
      [n.text, n.previous] = [n.previous, n.text];
      n.updated = Date.now();
      line = "Memory back to: " + n.text;
      break;
    }
    case "delete": {
      const n = find(req.id ?? "", folder);
      notes = notes.filter((x) => x !== n);
      line = "Memory deleted: " + n.text;
      break;
    }
    case "host_forget": {
      const h = hosts.find((x) => x.key === req.id);
      if (!h) throw new Error(`memory has no machine "${req.id}"`);
      hosts = hosts.filter((x) => x !== h);
      line = `Kyro forgot the machine ${h.label}.`;
      break;
    }
    case "set_settings": {
      const v = req.value ?? {};
      const before = settings.shared;
      if (v.on !== undefined) settings.on = v.on;
      if (v.auto !== undefined) settings.auto = v.auto;
      if (v.shared !== undefined) {
        settings.shared = v.shared && settings.sharedAvailable;
        settings.where = settings.shared ? code + "\\memory" : home + "\\memory";
      }
      const parts = ["Saved."];
      if (v.on !== undefined || v.auto !== undefined) parts.push("Sessions take it at their next new conversation.");
      if (v.shared !== undefined && v.shared !== before) parts.push("Sharing with Kyro Code applies to the sessions opened from now on: an open session keeps the memory it started with until it ends.");
      line = parts.join(" ");
      break;
    }
    default:
      throw new Error(`unknown memory action "${req.action}"`);
  }
  if (!listing) memVersion++;
  const empty = mockLook.memory === "empty";
  const mine = (n: { at: string }) => n.at === "user" || n.at === folder;
  let shown: MemoryNote[] = [];
  // a list's machines with their newest few visits; hosts with an id: that one with every visit
  let machines: MemoryHost[] = empty ? [] : hosts.map((h) => ({ ...h, activity: h.activity.slice(0, hostVisits), activities: h.activity.length }));
  let moreNotes = 0;
  let moreHosts = 0;
  const kind = req.action === "list" || req.action === "search" ? (req.kind ?? "") : "";
  if (!empty) {
    const pool = notes.filter((n) => (scope === "all" ? true : scope === "user" ? n.at === "user" : scope === "project" ? n.at === folder && n.at !== "user" : mine(n)) && (!kind || n.kind === kind));
    if (req.action === "search") {
      const words = norm(req.query ?? "").split(/\s+/).filter(Boolean);
      const hit = (s: string) => words.length > 0 && words.every((w) => norm(s).includes(w));
      shown = pool.filter((n) => hit([n.subject, n.text, ...n.hosts, ...n.tags].join(" "))).slice(0, 50).map((n) => plain(n, folder));
      machines = machines.filter((h) => hit([h.label, h.address, h.ct ? "ct" + h.ct : "", ...h.aliases, ...h.users].join(" ")));
    } else if (req.action === "hosts") {
      shown = [];
      if (req.id) {
        const h = hosts.find((x) => x.key === req.id);
        if (!h) throw new Error(`memory has no machine "${req.id}"`);
        machines = [{ ...h, activity: [...h.activity], activities: h.activity.length }];
      }
    } else {
      shown = pool.sort((a, b) => Math.max(b.saved, b.updated) - Math.max(a.saved, a.updated)).map((n) => plain(n, folder));
    }
    if (req.action !== "search" && req.limit && shown.length > req.limit) [moreNotes, shown] = [shown.length - req.limit, shown.slice(0, req.limit)];
    if (req.action !== "search" && !req.id && req.hostLimit && machines.length > req.hostLimit) [moreHosts, machines] = [machines.length - req.hostLimit, machines.slice(0, req.hostLimit)];
  }
  // what sharing brings, said before it is turned off: Kyro Code's notes and its imports
  const codeShares = settings.sharedAvailable ? { codeNotes: notes.length, codeImports: store.bundles.filter((b) => b.scope === "shared").length } : {};
  return {
    moreNotes: moreNotes || undefined,
    moreHosts: moreHosts || undefined,
    stamp: `v${memVersion} ${settings.where}`,
    notes: shown,
    hosts: machines,
    settings: { ...settings, ...codeShares },
    counts: {
      yours: empty ? 0 : notes.filter((n) => n.at === "user").length,
      project: empty ? 0 : notes.filter((n) => n.at === folder && n.at !== "user").length,
      machines: empty ? 0 : hosts.length,
    },
    line: line || undefined,
  };
}

/** Yours and this project's notes as a session's desktop.extensions lists them, newest first. */
export function extensionMemory(folder: string) {
  return notes
    .filter((n) => n.at === "user" || n.at === folder)
    .sort((a, b) => Math.max(b.saved, b.updated) - Math.max(a.saved, a.updated))
    .map((n) => ({ id: n.id, text: n.text, saved: n.saved, updated: n.updated || undefined, scope: n.scope as "user" | "project", kind: n.kind, subject: n.subject, hosts: n.hosts.length ? n.hosts : undefined }));
}

/** desktop.memory in a session: add, change or delete, as the Memory section's own requests. */
export async function sessionMemory(folder: string, args: string, id?: string, value?: { text: string; scope?: string; kind?: string; subject?: string }): Promise<void> {
  if (args === "add") await memory({ action: "add", folder, text: value?.text, scope: value?.scope === "user" ? "user" : "project", kind: value?.kind, subject: value?.subject });
  else if (args === "change") await memory({ action: "change", folder, id, text: value?.text });
  else if (args === "delete") await memory({ action: "delete", folder, id });
  else throw new Error("desktop.memory takes add, change or delete.");
}

export function mockSkills(): Pick<Backend, "skill" | "skillList" | "memory"> {
  return { skill, skillList, memory };
}
