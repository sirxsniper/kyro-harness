// Settings › Skills' own logic (SPEC 7.3): kyro skill's questions answered
// as the core's program wants them (CONTRACT.md 4b: each answer carries
// back the id of the question it answers), the skills grouped as the
// section lists them, and their words.

import type { SetupAsk, SetupLine, SetupResult, SkillBundle, SkillList, SkillRow } from "../../../lib/contract";

/** What a skill request carries back: the answers so far (CONTRACT.md 4b). */
export interface SkillAnswers {
  yes: boolean;
  answers: number[];
  asked: string[];
  /** The rows ticked in the pick list; null: none ticked yet. */
  picks: number[] | null;
  picksFor?: string;
}

/** The user's answer to one question: an option, the rows ticked in a pick list, or none (No, the dialog closed). */
export type SkillChoice = { option: number } | { picks: number[] } | undefined;

/** The engine's line when what a question shows changed since it was answered (cmd/kyro/desktop_setup.go deskAsker.ask). */
export function isChangedLine(l: SetupLine): boolean {
  return l.level === "warn" && /changed since you were asked/i.test(l.text);
}

export interface AskOptions {
  /** Answers a question without asking (the window asked it already: an inline confirm, its own pick list). */
  auto?: (ask: SetupAsk) => number | undefined;
  /** What a question answered so said (its preview) goes with the result, as what the engine wrote (text lines). */
  keepAuto?: boolean;
  /** At most this many calls (a question asked again and again stops there). */
  max?: number;
}

/**
 * Runs a kyro skill request through its questions. Each call starts the
 * engine again (it fetches again): it answers the questions it asks, in
 * order, only with the answers given for their ids, and stops at the first
 * one it has no answer for. So the answers go back in the order the
 * questions came, each with its question's id (asked), a pick list's with
 * its own (picksFor). When the engine says an answer was for a question it
 * no longer asks (what it would install changed: its warning), or asks one
 * already answered, the answers start over from a clean call and the user
 * sees the new question with that warning. Resolves with the result, or
 * undefined when the user said no.
 */
export async function askThrough(
  call: (a: SkillAnswers) => Promise<SetupResult>,
  ask: (r: SetupResult) => Promise<SkillChoice>,
  o: AskOptions = {},
): Promise<SetupResult | undefined> {
  let seq: { id: string; answer: number }[] = [];
  let picks: number[] | null = null;
  let picksFor: string | undefined;
  let carried: SetupLine[] = [];
  let kept: SetupLine[] = [];
  const max = o.max ?? 12;
  for (let round = 0; round < max; round++) {
    const r = await call({ yes: seq.length > 0 || picks !== null, answers: seq.map((s) => s.answer), asked: seq.map((s) => s.id), picks, picksFor });
    if (r.done || !r.ask) {
      const lines = [...carried, ...r.lines, ...kept];
      return lines.length !== r.lines.length ? { ...r, lines } : r;
    }
    const q = r.ask;
    const id = q.id ?? "";
    const changed = r.lines.some(isChangedLine);
    if (q.multi) {
      // the pick list again (its rows changed): the answers after it are asked again too
      if (changed || (picksFor !== undefined && picksFor !== id)) {
        picks = null;
        picksFor = undefined;
        seq = [];
      }
    } else if (seq.length > 0 && (changed || seq.some((s) => s.id === id))) {
      // the engine stopped at an answer given for another question: start the answers over
      seq = [];
      kept = [];
      carried = r.lines.filter(isChangedLine);
      continue;
    }
    const auto = o.auto?.(q);
    if (auto !== undefined && o.keepAuto && q.detail) kept = [...kept, ...q.detail.split("\n").filter((t) => t.trim()).map((text) => ({ level: "text", text }))];
    const shown = carried.length ? { ...r, lines: [...carried.filter((c) => !r.lines.some((l) => l.text === c.text)), ...r.lines] } : r;
    carried = [];
    const c: SkillChoice = auto !== undefined ? { option: auto } : await ask(shown);
    if (!c) return undefined;
    if ("picks" in c) {
      if (!c.picks.length) return undefined;
      picks = [...c.picks];
      picksFor = id;
      continue;
    }
    if (c.option < 0 || c.option >= q.options.length - 1) return undefined;
    seq = [...seq, { id, answer: c.option }];
  }
  throw new Error("Kyro asked the same question again and again, so nothing was changed. Try again.");
}

// ---- the list

export type GroupKey = "imports" | "yours" | "project" | "plugins" | "other" | "built";

export interface SkillGroup {
  key: GroupKey;
  title: string;
  /** Imports and plugins: their bundles, each with its skills. */
  bundles: { bundle: SkillBundle; rows: SkillRow[] }[];
  /** The others: their skills. */
  rows: SkillRow[];
}

const groupTitles: Record<GroupKey, string> = {
  imports: "Installed from links",
  yours: "Yours",
  project: "This project",
  plugins: "Plugins",
  other: "Other apps' folders",
  built: "Built into Kyro",
};

/** The skills as the section lists them: imports and plugins by bundle, then yours, this project's, other apps'
 * folders' and Kyro's own; a group with nothing in it is left out. */
export function groupSkills(list: SkillList): SkillGroup[] {
  const byName = new Map(list.bundles.map((b) => [b.name.toLowerCase(), b]));
  const groups = new Map<GroupKey, SkillGroup>();
  const group = (k: GroupKey) => {
    let g = groups.get(k);
    if (!g) groups.set(k, (g = { key: k, title: groupTitles[k], bundles: [], rows: [] }));
    return g;
  };
  // every bundle shows, also one with no skill of its own (a plugin of commands only, an import whose skills are off)
  for (const b of list.bundles) group(b.format ? "imports" : "plugins").bundles.push({ bundle: b, rows: [] });
  const seen = new Set<string>();
  for (const s of list.skills) {
    const key = s.name.toLowerCase() + "\u0000" + s.source;
    if (seen.has(key)) continue;
    seen.add(key);
    const b = s.bundle ? byName.get(s.bundle.toLowerCase()) : undefined;
    if (b) {
      group(b.format ? "imports" : "plugins").bundles.find((x) => x.bundle === b)!.rows.push(s);
      continue;
    }
    const k: GroupKey = s.source === "built-in" ? "built" : s.source === "user" ? "yours" : s.source.startsWith("project") ? "project" : s.source.startsWith("plugin") ? "plugins" : "other";
    group(k).rows.push(s);
  }
  const order: GroupKey[] = ["imports", "yours", "project", "plugins", "other", "built"];
  return order.map((k) => groups.get(k)).filter((g): g is SkillGroup => !!g && (g.bundles.length > 0 || g.rows.length > 0));
}

/** Kyro Code's imports left out while Kyro Desktop does not share with it: "Kyro Code's 2 skills added from links". */
export function unsharedWords(n: number): string {
  return `Kyro Code's ${n === 1 ? "1 skill added from a link" : `${n} skills added from links`}`;
}

/** "Skills in the prompt: 12.4 KB of 32 KB". */
export function budgetLine(bytes: number, budget: number): string {
  const kb = (n: number) => {
    const k = Math.round((n / 1024) * 10) / 10;
    return (Number.isInteger(k) ? k : k.toFixed(1)) + " KB";
  };
  return `Skills in the prompt: ${kb(bytes)} of ${kb(budget || 32768)}`;
}

/** The app a skill was written for, in words. */
export function originWord(origin: string): string {
  return (
    {
      claude: "Claude Code",
      anthropic: "Anthropic",
      pi: "pi",
      dsh: "DeepSeek Harness",
      agents: "Agent Skills",
      codex: "Codex",
      kyro: "Kyro",
    } as Record<string, string>
  )[origin] ?? "";
}

/** An import's format (the core's Layout kinds: internal/skillimport detect.go), in words. */
export function formatWord(format: string): string {
  return (
    {
      skill: "one skill",
      "skill-collection": "skills from a collection",
      "flat-skills": "skills (single files)",
      "claude-plugin": "Claude Code plugin",
      "claude-marketplace": "Claude Code marketplace",
      "pi-package": "pi package",
      "dsh-bundle": "DeepSeek Harness plugin",
      "dsh-index": "DeepSeek Harness plugin",
      "kyro-plugin": "Kyro plugin",
    } as Record<string, string>
  )[format] ?? "skills";
}

/** Where an import came from, shortly: "github.com/anthropics/skills · skills/pdf". */
export function fromWords(from: string): string {
  return from
    .replace(/^https?:\/\//, "")
    .replace(/\.git$/, "")
    .replace(/\/tree\/[^/]+\/?/, " · ")
    .replace(/\/blob\/[^/]+\//, " · ");
}

/** A bundle's line: where it is from, its commit and format, and its scope. */
export function bundleLine(b: SkillBundle): string {
  if (b.state === "problem") return "not loaded: " + (b.problem || "a problem");
  if (b.state === "replaced") return "not used: " + (b.replacedBy || "another copy") + " is used instead";
  const parts = [b.from ? fromWords(b.from) : "", b.commit ? b.commit.slice(0, 7) : "", b.format ? formatWord(b.format) : "Kyro plugin"];
  if (b.scope === "project") parts.push("this project");
  if (b.scope === "shared") parts.push("shared with Kyro Code");
  return parts.filter(Boolean).join(" · ");
}

/** The source chip of a skill outside a bundle. */
export function sourceWord(s: SkillRow): string {
  if (s.source === "built-in") return "built in";
  if (s.source === "user") return "yours";
  if (s.source === "project") return "this project";
  const p = /^project \((.*)\)$/.exec(s.source);
  if (p) return "this project (" + p[1] + ")";
  const m = /^other \((.*)\)$/.exec(s.source);
  if (m) return m[1].replace(/^.*[\\/](\.[^\\/]+)[\\/]skills$/, "$1");
  return s.source.replace(/^plugin /, "plugin: ");
}

/** A pick list's words from its yes ("Install", "Update", "Import"): what its rows are, its hint. */
export function pickWords(verb: string): { rows: string; hint: string } {
  switch (verb) {
    case "Update":
      return { rows: "Imports to update", hint: "Update brings the ticked ones up to date now; what each changes is listed above." };
    case "Import":
      return { rows: "Skills to import", hint: "Import copies the ticked skills into Kyro's folder now. They add instructions only: nothing in them runs by itself." };
    default:
      return { rows: "Skills to install", hint: "Install adds the ticked skills now. They add instructions only: nothing in them runs by itself; a plugin that runs programs asks again." };
  }
}

/** A folder of other apps' skills: how many it has, and how many of them a skill of the same name hides. */
export function folderLine(f: { count: number; hidden?: number }): string {
  if (!f.count) return "empty";
  const n = f.count === 1 ? "1 skill" : `${f.count} skills`;
  return f.hidden ? `${n}, ${f.hidden} hidden by one of the same name` : n;
}

/** A bundle with no skill row of its own: why. */
export function noRowsLine(b: SkillBundle): string {
  if (b.state === "off") return "Turned off: its skills are left out.";
  if (b.skills.length) return `Its skills (${b.skills.join(", ")}) are hidden by skills of the same name elsewhere.`;
  return "No skills of its own (commands, agents or programs only).";
}

/** A skill's switch: on, also "user-only" (on, started by you only). The state is the settings' now; afterReload says
 * what a session's loaded list becomes once it reloads. */
export function skillOn(s: SkillRow): boolean {
  return s.state !== "off";
}
