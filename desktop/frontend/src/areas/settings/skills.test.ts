// Settings › Skills and Memory (SPEC 7.3): kyro skill's questions answered
// as the core's program takes them (each answer with its question's id,
// CONTRACT.md 4b), the lists grouped and worded, the mock's skills and
// memory (ask-then-do, a pick list, a source that changed, the memory
// store), and the sections, the pick list and the first run's shared memory
// line as they draw (svelte/server). What only a running page does (a
// click, a focus) is the mock specs' (e2e/specs/mock-skills.spec.ts,
// mock-memory.spec.ts).

import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Component } from "svelte";
import { render } from "svelte/server";
import type { MemoryResult, SetupResult, SkillList } from "../../lib/contract";
import { mockBackend } from "../../lib/backend/mock";
import { changedLine, resetMockSkills } from "../../lib/backend/mock/skills";
import { EngineLink } from "./engine.svelte";
import { SetupAsks, settingsKey, type SettingsCtx } from "./ctx.svelte";
import { askThrough, budgetLine, bundleLine, groupSkills, isChangedLine, sourceWord, type SkillAnswers } from "./sections/skills";
import { hostLine, kindWord, noteWhen, noteWhere, ofKind, press, scopeOf } from "./sections/memory";
import Skills from "./sections/Skills.svelte";
import Memory from "./sections/Memory.svelte";
import SkillPick from "./dialogs/SkillPick.svelte";
import ImportForm from "./firstrun/ImportForm.svelte";

vi.hoisted(() => {
  const g = globalThis as { location?: unknown; window?: unknown };
  g.location ??= { search: "", href: "http://127.0.0.1/", origin: "http://127.0.0.1", hostname: "127.0.0.1" };
  g.window ??= globalThis;
});

const html = (body: string) => body.replace(/<!--[^>]*-->/g, "");
const ask = (id: string, options = ["Install", "No"], more: Partial<NonNullable<SetupResult["ask"]>> = {}): SetupResult => ({ done: false, lines: [], ask: { title: "Install it?", detail: "", options, id, ...more } });
const done: SetupResult = { done: true, lines: [{ level: "ok", text: "Installed." }], reload: true };

describe("kyro skill's questions (askThrough)", () => {
  it("sends each answer back with its question's id, in the order they came", async () => {
    const calls: SkillAnswers[] = [];
    const engine = async (a: SkillAnswers) => {
      calls.push(a);
      if (a.asked[0] !== "clash") return ask("clash", ["Install as pdf-2", "Replace pdf", "No"]);
      if (a.asked[1] !== "confirm") return ask("confirm");
      return done;
    };
    const answers = [1, 0];
    const r = await askThrough(engine, async () => ({ option: answers.shift()! }));
    expect(r).toBe(done);
    expect(calls.map((c) => [c.yes, c.answers, c.asked])).toEqual([
      [false, [], []],
      [true, [1], ["clash"]],
      [true, [1, 0], ["clash", "confirm"]],
    ]);
    expect(calls.every((c) => c.picks === null)).toBe(true);
  });

  it("answers a pick list with the rows ticked and the list's id, and nothing ticked installs nothing", async () => {
    const calls: SkillAnswers[] = [];
    const engine = async (a: SkillAnswers) => {
      calls.push(a);
      if (a.picksFor !== "list") return ask("list", ["Install", "No"], { multi: true, items: [{ label: "pdf", detail: "", on: false }, { label: "docx", detail: "", on: false }] });
      return done;
    };
    expect(await askThrough(engine, async () => ({ picks: [1] }))).toBe(done);
    expect(calls[1]).toMatchObject({ yes: true, picks: [1], picksFor: "list", answers: [], asked: [] });
    calls.length = 0;
    expect(await askThrough(engine, async () => ({ picks: [] }))).toBeUndefined();
    expect(calls).toHaveLength(1);
  });

  it("stops at No, at a closed dialog, and at the last option", async () => {
    let n = 0;
    const engine = async () => (n++, ask("q", ["Install, programs off", "Install with them on", "No"]));
    expect(await askThrough(engine, async () => ({ option: 2 }))).toBeUndefined();
    expect(await askThrough(engine, async () => undefined)).toBeUndefined();
    expect(n).toBe(2);
  });

  it("starts the answers over when the engine says what it would install changed, showing its warning once", async () => {
    // the source moved after the first answer: the engine asks a new question (warning), the window calls again clean
    let moved = false;
    const calls: SkillAnswers[] = [];
    const engine = async (a: SkillAnswers): Promise<SetupResult> => {
      calls.push(a);
      if (a.asked.length && !moved) {
        moved = true;
        return { ...ask("q2"), lines: [{ level: "warn", text: changedLine }] };
      }
      const id = moved ? "q2" : "q1";
      return a.asked[0] === id ? done : ask(id);
    };
    const shown: SetupResult[] = [];
    const r = await askThrough(engine, async (q) => (shown.push(q), { option: 0 }));
    expect(r?.done).toBe(true);
    expect(calls.map((c) => c.asked)).toEqual([[], ["q1"], [], ["q2"]]);
    expect(shown.map((q) => q.ask?.id)).toEqual(["q1", "q2"]);
    expect(shown[1].lines.filter(isChangedLine)).toHaveLength(1);
  });

  it("asks a question answered already again from a clean start, and gives up on one asked forever", async () => {
    const engine = async () => ask("same");
    await expect(askThrough(engine, async () => ({ option: 0 }), { max: 6 })).rejects.toThrow(/asked the same question again and again/);
  });

  it("answers a question the window asked itself (an inline confirm) without showing it", async () => {
    const shown: unknown[] = [];
    const engine = async (a: SkillAnswers) => (a.asked[0] === "rm" ? done : { ...ask("rm", ["Remove it", "No"]), ask: { title: "Remove pdf?", detail: "", options: ["Remove it", "No"], id: "rm" } });
    const r = await askThrough(engine, async (q) => (shown.push(q), undefined), { auto: (q) => (/^remove/i.test(q.title) && q.options.length === 2 ? 0 : undefined) });
    expect(r).toBe(done);
    expect(shown).toEqual([]);
  });
});

const list: SkillList = {
  skills: [
    { name: "frontend-design", description: "Pages.", source: "built-in", bundle: "", origin: "kyro", from: "", state: "on", hidden: false, dir: "" },
    { name: "pdf", description: "PDF files.", source: "plugin pdf", bundle: "pdf", origin: "anthropic", from: "https://github.com/anthropics/skills/tree/main/skills/pdf", state: "off", hidden: false, dir: "C:\\p\\pdf" },
    { name: "brave-search", description: "Brave.", source: "plugin pi-skills", bundle: "pi-skills", origin: "pi", from: "git:github.com/badlogic/pi-skills", state: "on", hidden: false, offInCode: true, dir: "" },
    { name: "changelog-entry", description: "Changelog.", source: "plugin git-tools", bundle: "git-tools", origin: "kyro", from: "", state: "on", hidden: false, dir: "" },
    { name: "release", description: "Release.", source: "user", bundle: "", origin: "kyro", from: "", state: "user-only", hidden: false, dir: "" },
    { name: "php-console", description: "PHP.", source: "project", bundle: "", origin: "kyro", from: "", state: "on", hidden: false, dir: "" },
    { name: "webapp-testing", description: "Playwright.", source: "other (C:\\Users\\you\\.claude\\skills)", bundle: "", origin: "other", from: "", state: "on", hidden: false, dir: "" },
  ],
  bundles: [
    { name: "pdf", scope: "user", from: "https://github.com/anthropics/skills/tree/main/skills/pdf", commit: "719bc4d1234", format: "agent-skills", harness: "", state: "on", programsOn: false, runsPrograms: false, skills: ["pdf"] },
    { name: "pi-skills", scope: "shared", from: "git:github.com/badlogic/pi-skills", commit: "a41f0c7", format: "pi-package", harness: "", state: "on", programsOn: false, runsPrograms: true, skills: ["brave-search"] },
    { name: "git-tools", scope: "user", from: "", commit: "", format: "", harness: "", state: "on", programsOn: false, runsPrograms: false, skills: ["changelog-entry"] },
  ],
  found: [
    { id: "claude", title: "Claude Code", folders: ["C:\\Users\\you\\.claude\\skills"], count: 2, skills: ["webapp-testing", "mcp-builder"] },
    { id: "dsh", title: "DeepSeek Harness", folders: [], count: 0, skills: [], note: "No skills here." },
  ],
  folders: [{ dir: "C:\\Users\\you\\.claude\\skills", count: 1 }],
  promptBytes: 12698,
  promptBudget: 32768,
};

describe("the skills list's words", () => {
  it("groups imports and plugins by bundle, then yours, this project's, other apps' folders and Kyro's own", () => {
    const g = groupSkills(list);
    expect(g.map((x) => x.title)).toEqual(["Installed from links", "Yours", "This project", "Plugins", "Other apps' folders", "Built into Kyro"]);
    expect(g[0].bundles.map((b) => [b.bundle.name, b.rows.map((r) => r.name)])).toEqual([
      ["pdf", ["pdf"]],
      ["pi-skills", ["brave-search"]],
    ]);
    expect(g[3].bundles[0].rows.map((r) => r.name)).toEqual(["changelog-entry"]);
    expect(groupSkills({ ...list, skills: [], bundles: [] })).toEqual([]);
  });

  it("says the budget, a bundle and a source as the section shows them", () => {
    expect(budgetLine(12698, 32768)).toBe("Skills in the prompt: 12 KB of 32 KB");
    expect(budgetLine(1536, 32768)).toBe("Skills in the prompt: 1.5 KB of 32 KB");
    expect(bundleLine(list.bundles[0])).toBe("github.com/anthropics/skills · skills/pdf · 719bc4d · Agent Skills");
    expect(bundleLine(list.bundles[1])).toBe("git:github.com/badlogic/pi-skills · a41f0c7 · pi package · shared with Kyro Code");
    expect(bundleLine({ ...list.bundles[0], state: "problem", problem: "no SKILL.md" })).toBe("not loaded: no SKILL.md");
    expect(sourceWord(list.skills[6])).toBe(".claude");
    expect(sourceWord(list.skills[5])).toBe("this project");
  });
});

describe("the memory section's words", () => {
  it("asks for the notes the chips choose, never with both of the pair off", () => {
    expect(scopeOf({ project: true, yours: true, all: false }, true)).toBe("");
    expect(scopeOf({ project: true, yours: false, all: false }, true)).toBe("project");
    expect(scopeOf({ project: false, yours: true, all: false }, true)).toBe("user");
    expect(scopeOf({ project: true, yours: true, all: false }, false)).toBe("user");
    expect(scopeOf({ project: false, yours: false, all: true }, true)).toBe("all");
    const both = { project: true, yours: true, all: false };
    expect(press(both, "yours")).toEqual({ project: true, yours: false, all: false });
    expect(press(press(both, "yours"), "project")).toEqual({ project: true, yours: false, all: false });
    expect(press(both, "all")).toEqual({ project: false, yours: false, all: true });
    expect(press(press(both, "all"), "yours")).toEqual({ project: false, yours: true, all: false });
  });

  it("says a note's kind, place and date, and a machine's line", () => {
    const n = { id: "u-1", scope: "user", project: "", kind: "host", subject: "ct132", hosts: [], tags: [], text: "t", source: "model", saved: Date.UTC(2026, 11, 28, 12, 15), updated: 0 };
    expect(kindWord("host")).toBe("Machine");
    expect(kindWord("user")).toBe("About you");
    expect(noteWhere(n)).toBe("yours");
    expect(noteWhere({ ...n, scope: "project", readOnly: true, folder: "D:\\Projects\\poll-app" })).toBe("poll-app");
    expect(noteWhen(n, Date.UTC(2026, 11, 28, 13))).toMatch(/^saved 28 Dec \d\d:\d\d by Kyro$/);
    expect(noteWhen({ ...n, updated: Date.UTC(2026, 11, 28, 14) }, Date.UTC(2026, 11, 28, 15))).toMatch(/^changed 28 Dec/);
    expect(ofKind([n, { ...n, id: "u-2", kind: "note" }], "host").map((x) => x.id)).toEqual(["u-1"]);
    const h = { key: "192.0.2.4#ct132", label: "192.0.2.4 CT 132 (root)", address: "192.0.2.4", ct: "132", via: "192.0.2.4", users: ["root"], aliases: [], projects: ["D:\\Projects\\charades"], first: 0, last: Date.UTC(2026, 11, 28, 12, 5), activity: [] };
    expect(hostLine(h, Date.UTC(2026, 11, 28, 13))).toMatch(/^CT 132 on 192\.0\.2\.4 · root · last used 28 Dec \d\d:\d\d · in charades$/);
  });
});

describe("the mock's skills and memory", () => {
  beforeEach(() => resetMockSkills());

  it("asks before it installs, with the question's id; a yes for another id is asked again", async () => {
    const b = mockBackend({ speed: 0 });
    const src = "https://github.com/anthropics/skills/tree/main/skills/canvas-design";
    const first = await b.skill({ action: "add", source: src });
    expect(first.done).toBe(false);
    expect(first.ask?.id).toBeTruthy();
    expect(first.ask?.detail).toContain("It adds instructions only");
    const wrong = await b.skill({ action: "add", source: src, yes: true, answers: [0], asked: ["another"] });
    expect(wrong.done).toBe(false);
    expect(wrong.lines.some(isChangedLine)).toBe(true);
    const yes = await b.skill({ action: "add", source: src, yes: true, answers: [0], asked: [first.ask!.id!] });
    expect(yes.done).toBe(true);
    expect(yes.reload).toBe(true);
    expect((await b.skillList({})).skills.map((s) => s.name)).toContain("canvas-design");
  });

  it("gives a collection's pick list, installs the rows ticked for that list only", async () => {
    const b = mockBackend({ speed: 0 });
    const src = "https://github.com/anthropics/skills";
    const first = await b.skill({ action: "add", source: src });
    expect(first.ask?.multi).toBe(true);
    expect(first.ask?.items?.map((i) => i.label)).toContain("pptx");
    const stale = await b.skill({ action: "add", source: src, yes: true, picks: [1], picksFor: "an old list" });
    expect(stale.ask?.multi).toBe(true);
    expect(stale.lines.some(isChangedLine)).toBe(true);
    const r = await b.skill({ action: "add", source: src, yes: true, picks: [1], picksFor: first.ask!.id });
    expect(r.done).toBe(true);
    const l = await b.skillList({});
    expect(l.skills.find((s) => s.name === "pptx")?.bundle).toBe("anthropic-skills");
    expect(l.skills.find((s) => s.name === "xlsx")?.state).toBe("off"); // one there already keeps its switch
  });

  it("refuses a link it cannot read, and turns skills and bundles on and off", async () => {
    const b = mockBackend({ speed: 0 });
    await expect(b.skill({ action: "add", source: "not a link" })).rejects.toThrow(/Kyro cannot tell what "not a link" is/);
    await b.skill({ action: "off", name: "pdf" });
    expect((await b.skillList({})).skills.find((s) => s.name === "pdf")?.state).toBe("off");
    await b.skill({ action: "off", name: "hookify", bundle: true });
    expect((await b.skillList({})).skills.find((s) => s.name === "writing-rules")?.state).toBe("off");
  });

  it("keeps memory: yours and a project's, a search that finds CT 132, a change undone, a password refused", async () => {
    const b = mockBackend({ speed: 0 });
    const folder = "D:\\Projects\\kyro-console";
    const all = await b.memory({ action: "list", folder });
    expect(all.counts).toEqual({ yours: 3, project: 2, machines: 3 });
    const found = await b.memory({ action: "search", query: "LXC 132", folder });
    expect(found.notes.map((n) => n.subject)).toEqual(["ct132 charades"]);
    expect(found.hosts.map((h) => h.key)).toEqual(["192.0.2.4#ct132"]);
    const dev = all.notes.find((n) => n.subject === "dev server")!;
    await b.memory({ action: "change", id: dev.id, text: "Port 8124.", folder });
    const back = await b.memory({ action: "undo", id: dev.id, folder });
    expect(back.notes.find((n) => n.id === dev.id)?.text).toContain("localhost:8123");
    await expect(b.memory({ action: "add", text: "password: hunter2hunter2", folder })).rejects.toThrow(/password, key or token/);
    const other = await b.memory({ action: "list", scope: "all", folder });
    expect(other.notes.find((n) => n.text.includes("polls.db"))?.readOnly).toBe(true);
    const off = await b.memory({ action: "set_settings", value: { auto: false }, folder });
    expect(off.settings.auto).toBe(false);
    expect(off.line).toContain("next new conversation");
  });
});

// ---- the sections as they draw

const ctxFor = (folder = "D:\\Projects\\kyro-console", app: Partial<SettingsCtx["app"]> = {}): SettingsCtx => ({
  backend: mockBackend({ speed: 0 }),
  engine: new EngineLink(),
  prefs: undefined as never,
  setup: new SetupAsks(),
  app: { name: "Kyro Desktop", version: "0.1.3", coreVersion: "", platform: "windows", home: "C:\\h", dev: false, isolated: false, portable: false, ...app },
  update: { info: undefined },
  folder,
  open: () => undefined,
  go: () => undefined,
});
// eslint-disable-next-line @typescript-eslint/no-explicit-any
const draw = (c: Component<any>, props: Record<string, unknown>, ctx = ctxFor()) => html(render(c, { props, context: new Map([[settingsKey, ctx]]) }).body);

describe("Skills as it draws", () => {
  it("lists each group's skills with a switch named by the skill, the bundles, other apps and the budget", () => {
    const b = draw(Skills, { initial: list });
    const heads = [...b.matchAll(/<h4[^>]*>([^<]*)<\/h4>/g)].map((m) => m[1]);
    expect(heads).toEqual(["Installed from links", "Yours", "This project", "Plugins", "Other apps' folders", "Built into Kyro"]);
    expect(b).toMatch(/role="switch"[^>]*aria-checked="false"[^>]*aria-label="pdf"/);
    expect(b).toMatch(/role="switch"[^>]*aria-checked="true"[^>]*aria-label="release"/);
    expect(b).toContain("you start it");
    expect(b).toContain("off in Kyro Code");
    expect(b).toContain("Programs off");
    expect(b).toContain("Turn on…");
    expect(b).toContain("Skills in the prompt: 12 KB of 32 KB");
    expect(b).toContain("Import…");
    expect(b).toContain("Use in place");
    expect(b).toContain("No skills here.");
    expect(b).toContain("C:\\Users\\you\\.claude\\skills");
    expect(b).toContain("Link, folder, or claude:/pi:/dsh: and a name");
  });

  it("says when there is nothing yet, waits with placeholders, and keeps skills for a project only when one is open", () => {
    expect(draw(Skills, { initial: { ...list, skills: [], bundles: [], found: [], folders: [] } })).toContain("No skills yet. Add one from a link above");
    const loading = draw(Skills, {});
    expect(loading).toMatch(/class="skeleton[^"]*" aria-busy="true"/);
    const none = draw(Skills, { initial: list }, ctxFor(""));
    expect(none).toContain("Open a project to keep skills in it");
    expect(none).toMatch(/<input type="checkbox"[^>]*disabled/);
  });
});

const mem: MemoryResult = {
  notes: [
    { id: "u-1", scope: "user", project: "", kind: "host", subject: "ct132 charades", hosts: ["192.0.2.4"], tags: [], text: "CT 132 runs the page.", source: "model", saved: 1, updated: 0, previous: "older" },
    { id: "p-2", scope: "project", project: "poll-app-1", folder: "D:\\Projects\\poll-app", kind: "project", subject: "", hosts: [], tags: [], text: "Votes in SQLite.", source: "user", saved: 1, updated: 0, readOnly: true },
  ],
  hosts: [{ key: "192.0.2.4#ct132", label: "192.0.2.4 CT 132 (root)", address: "192.0.2.4", ct: "132", via: "192.0.2.4", users: ["root"], aliases: [], projects: [], first: 1, last: 2, activity: [] }],
  settings: { on: true, auto: true, shared: true, sharedAvailable: true, where: "C:\\Users\\you\\.kyro\\memory" },
  counts: { yours: 1, project: 0, machines: 1 },
};

describe("Memory as it draws", () => {
  it("shows the switches, where it is kept, the notes (another project's without Change) and the machines", () => {
    const b = draw(Memory, { initial: mem });
    expect(b).toMatch(/role="switch"[^>]*aria-checked="true"[^>]*aria-label="Memory"/);
    expect(b).toMatch(/role="switch"[^>]*aria-checked="true"[^>]*aria-label="Automatic saving"/);
    expect(b).toMatch(/role="switch"[^>]*aria-checked="true"[^>]*aria-label="Share with Kyro Code"/);
    expect(b).toContain("C:\\Users\\you\\.kyro\\memory");
    expect(b).toContain("ct132 charades");
    expect(b).toContain(">Machine<");
    expect(b.match(/>Change</g)).toHaveLength(1);
    expect(b).toContain("poll-app");
    expect(b).toContain("192.0.2.4 CT 132 (root)");
    expect(b).toContain("Show what was done");
    expect(b).toContain("1 yours · 0 this project");
  });

  it("greys out automatic saving while memory is off, and says why sharing is not offered", () => {
    const off = draw(Memory, { initial: { ...mem, settings: { ...mem.settings, on: false, shared: false, sharedAvailable: false } } });
    expect(off).toMatch(/role="switch"[^>]*aria-checked="false"[^>]*aria-label="Automatic saving"[^>]*aria-disabled="true"/);
    expect(off).toContain("Memory is off: Kyro neither saves nor reads these notes");
    expect(off).toContain("Kyro Code is not on this computer");
    // a portable or test home keeps its own memory: no switch at all
    const portable = draw(Memory, { initial: { ...mem, settings: { ...mem.settings, sharedAvailable: false } } }, ctxFor("D:\\p", { portable: true }));
    expect(portable).not.toContain("Share with Kyro Code");
  });

  it("says when there is nothing, and waits with placeholders", () => {
    const empty = draw(Memory, { initial: { ...mem, notes: [], hosts: [] } });
    expect(empty).toContain("Kyro remembers nothing here yet");
    expect(empty).toContain("No machines yet. Kyro records the ones it works on over ssh, scp and pct");
    expect(draw(Memory, {})).toMatch(/class="skeleton[^"]*" aria-busy="true"/);
  });
});

describe("the pick list and the first run's memory line", () => {
  it("draws a pick list's rows with their lines, nothing ticked, Install off", () => {
    const setup = new SetupAsks();
    setup.current = {
      ask: { title: "Which of github.com/anthropics/skills?", detail: "", options: ["Install", "No"], multi: true, id: "l", items: [{ label: "pdf", detail: "PDF files.", on: false }, { label: "docx", detail: "Word.", on: true }] },
      lines: [],
      answer: () => undefined,
      pick: () => undefined,
    };
    const b = draw(SkillPick, { setup });
    expect(b).toContain("Which of github.com/anthropics/skills?");
    expect(b).toContain("PDF files.");
    expect(b).toContain("1 of 2 ticked");
    expect(b).toMatch(/<button[^>]*class="btn primary[^"]*"[^>]*>Install<\/button>/);
  });

  it("says memory is shared with Kyro Code, with nothing to copy, when the offer says so", () => {
    const offer = { available: true, declined: false, from: "C:\\Users\\you\\.kyro", servers: [], instructions: true, skills: 0, commands: 0, agents: 0, guides: 0, mcpServers: 0, plugins: 0, memory: 3, exaKey: false, settings: false };
    const shared = draw(ImportForm, { backend: mockBackend({ speed: 0 }), offer: { ...offer, memory_shared: true }, onnotnow: () => undefined, ondone: () => undefined });
    expect(shared).toContain("Memory: shared with Kyro Code");
    expect(shared).toContain("Your instructions");
    expect(shared).not.toContain("Your instructions and memory");
    const copied = draw(ImportForm, { backend: mockBackend({ speed: 0 }), offer, onnotnow: () => undefined, ondone: () => undefined });
    expect(copied).toContain("Your instructions and memory");
    expect(copied).toContain("(3 notes)");
  });
});
