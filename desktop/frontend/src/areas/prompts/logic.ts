// What the prompts area works out from the engine's items: plain functions,
// no framework, so the components stay small and the tests read them
// directly. The engine's boxes are internal/tui/boxes.go (the permission
// box, the question box, their keys), internal/tui/remote_prompts.go (the
// items), internal/permission (why a call asks) and internal/tools (the
// questions a plan, a goal, a workflow's checks and its stop ask).

import type { DesktopPart, FieldFields, Item, Mode, PermissionFields, PickerFields, QuestionFields } from "../../lib/contract";

/** A card ignores keys this long after it appears: the terminal's boxSettle. */
export const settleMs = 600;
/** Typing into the message holds a new card this long after the last key: typingHold. */
export const typingHoldMs = 1500;

// ---------------------------------------------------------------- permission

/** The kinds asked every time, in every mode (Bypass too), with the
 * permission check's own reason line (internal/permission/permission.go). */
export const guardReasons: Record<string, string> = {
  kyro: "changes one of Kyro's own files: asked every time",
  "secret-use": "uses a password or key you typed into the chat: asked every time",
  "kyro-secret": "reads Kyro's own sign-ins or keys: asked every time",
  unboxed: "runs outside the sandbox: asked every time",
  "stop-other": "stops a program Kyro did not start: asked every time",
  "run-as": "runs a program as another user or with more rights: asked every time",
  account: "changes a user account: asked every time",
  "desktop-input": "presses keys or clicks on the desktop: asked every time",
};

/** An every-time guard: no "don't ask again" (the engine offers only two answers). */
export function isGuard(f: PermissionFields): boolean {
  return f.category in guardReasons || !f.options?.some((o) => o.id === "always");
}

/** The danger chip a call's kind raises (the same words as the tool rows). */
export function dangerWord(category: string): string {
  switch (category) {
    case "delete":
      return "DELETES";
    case "leave":
      return "SENDS OUT";
    case "stop":
    case "stop-other":
      return "STOPS";
    case "system":
    case "run-as":
    case "account":
    case "desktop-input":
      return "SYSTEM";
    case "discard":
      return "DISCARDS";
    case "secrets":
    case "secret-use":
    case "kyro-secret":
      return "SECRETS";
    case "disaster":
      return "DISASTER";
  }
  return "";
}

/** "Why it asks": the reason (with the part of the call that makes it ask),
 * and for a guard whose check words its own question, that question as a
 * second row, whole. */
export function whyRows(f: PermissionFields): { reason: string; detail: string; question: string } {
  const guard = guardReasons[f.category];
  const reason = (f.reason ?? "").trim();
  if (guard) {
    // The item's reason is the check's own question when it worded one
    // ("Stop ssh.exe (PID 812), which Kyro did not start? ..."); the
    // kind's line is the first row either way.
    const question = reason && reason !== guard ? reason : "";
    return { reason: guard, detail: question ? "" : (f.detail ?? "").trim(), question };
  }
  let detail = (f.detail ?? "").trim();
  if (detail && normSpace(detail) === normSpace(commandOf(f).command)) detail = "";
  if (!detail && (f.tool === "write_file" || f.tool === "edit")) detail = f.preview?.path || str(f.input?.file_path) || "";
  return { reason: reason || "needs your answer", detail, question: "" };
}

/** The "Undo" row: what Undo can bring back after this call. */
export function undoLine(category: string): string {
  switch (category) {
    case "edit":
    case "delete":
    case "discard":
      return "project files can be restored with Undo; files git ignores cannot";
    case "leave":
      return "what is sent off this machine cannot be undone from here";
  }
  return "";
}

/** The card's title, as the terminal's box words it (permLook, changeLook). */
export interface PermissionHead {
  /** "Kyro wants to change", "Kyro wants to run this command"… */
  text: string;
  /** The file, drawn after text. */
  path?: string;
  added?: number;
  removed?: number;
  /** A new file's lines. */
  lines?: number;
}

export function permissionHead(f: PermissionFields): PermissionHead {
  const tool = f.tool;
  if (tool === "write_file" || tool === "edit") {
    const pv = f.preview;
    const path = pv?.path || str(f.input?.file_path) || f.summary;
    if (!pv || pv.error) return { text: "Kyro wants to change", path };
    if (pv.new_file) return { text: "Kyro wants to create", path, lines: pv.added };
    return { text: tool === "write_file" ? "Kyro wants to replace" : "Kyro wants to change", path, added: pv.added, removed: pv.removed };
  }
  if (checksOf(f).length) return { text: "Kyro wants to run these checks" + checksWhere(f.input) };
  if (tool === "run_shell_command") return { text: "Kyro wants to run this command" };
  if (tool === "web_search" || tool === "web_fetch" || tool === "screenshot") return { text: "Kyro wants to go on the web" };
  if (tool === "browser") {
    const action = str(f.input?.action).trim().toLowerCase();
    return { text: action === "open" || action === "" ? "Kyro wants to open this page in its browser" : "Kyro wants to use this page in its browser" };
  }
  return { text: "Kyro wants to use " + toolLabel(tool, f.title) };
}

/** A tool's name as the screen shows it: an MCP tool as "server · tool". */
export function toolLabel(tool: string, title = ""): string {
  const i = tool.indexOf("__");
  if (i > 0) return tool.slice(0, i) + " · " + tool.slice(i + 2);
  const known: Record<string, string> = {
    read_file: "Read",
    write_file: "Write",
    edit: "Edit",
    glob: "Find",
    grep_search: "Search",
    repo_map: "Map",
    run_shell_command: "Shell",
    todo_write: "Tasks",
    workflow: "Workflow",
    ask_user: "Ask",
    approve_plan: "Approve",
    web_search: "Web",
    web_fetch: "Fetch",
    screenshot: "Screenshot",
    browser: "Browser",
    verify: "Checks",
    try_checks: "Try",
    memory: "Memory",
    // the tool's name before it was memory: old conversations' calls keep their label
    save_memory: "Memory",
    agent: "Agent",
    lsp: "Code",
    skill: "Skill",
    jobs: "Jobs",
    session_search: "Recall",
    codemode: "Script",
  };
  if (known[tool]) return known[tool];
  const m = /^Allow (.+)\?$/.exec(title.trim());
  return m ? m[1] : tool;
}

/** Where try_checks runs, for the title (checksWhere). */
function checksWhere(input: Record<string, unknown> | undefined): string {
  const where = str(input?.where).trim();
  const variants = Array.isArray(input?.variants) && (input?.variants as unknown[]).length > 0;
  if (where === "head") return " in the clean copy of the last commit";
  if (where === "copy" || variants) return " in a fresh copy of the project";
  if (where === "" || where === "project" || where === ".") return "";
  return " in " + where;
}

/** The checks a call runs (permission.CheckList): verify, a workflow's
 * start or its checks, try_checks. */
export function checksOf(f: PermissionFields): string[] {
  const input = f.input ?? {};
  switch (f.tool) {
    case "verify":
    case "try_checks":
      return listArg(input.checks);
    case "workflow": {
      const action = str(input.action).trim();
      if (action === "checks" || (action === "start" && str(input.plan_file).trim() !== "")) return listArg(input.checks);
      return [];
    }
  }
  return [];
}

/** A workflow's goal, shown above its checks when it starts. */
export function workflowGoal(f: PermissionFields): string {
  if (f.tool !== "workflow" || str(f.input?.action).trim() !== "start") return "";
  return str(f.input?.goal).split("\n")[0].trim();
}

function listArg(v: unknown): string[] {
  let raw: string[] = [];
  if (Array.isArray(v)) raw = v.filter((x) => x != null).map((x) => (typeof x === "string" ? x : String(x)));
  else if (typeof v === "string") {
    try {
      const parsed = JSON.parse(v);
      raw = Array.isArray(parsed) ? parsed.map(String) : [v];
    } catch {
      raw = [v];
    }
  }
  return raw.filter((s) => s.trim() !== "");
}

/** A command call's command and the folder it runs in. */
export function commandOf(f: PermissionFields): { command: string; directory: string } {
  if (f.tool !== "run_shell_command") return { command: "", directory: "" };
  return { command: str(f.input?.command) || f.summary || "", directory: str(f.input?.directory).trim() };
}

/** Text with `code` spans: the rule in "don't ask again for `git push`". */
export function codeSpans(text: string): { text: string; code: boolean }[] {
  const out: { text: string; code: boolean }[] = [];
  const parts = text.split("`");
  if (parts.length % 2 === 0) return [{ text, code: false }]; // an odd backtick: as it is
  parts.forEach((p, i) => {
    if (p) out.push({ text: p, code: i % 2 === 1 });
  });
  return out;
}

/** An answer's label as the card draws it: the rule "don't ask again"
 * saves for file edits is named as Settings › Permission rules names it,
 * the code chip `edits` (Permission board), not the engine's "editing
 * files"; a command's rule already comes as code (`git push`). */
export function choiceLabel(label: string): string {
  return label.replace(/\bdon't ask again for editing files in this project\b/, "don't ask again for `edits` in this project");
}

/** The mode Shift+Tab moves to: Ask, Auto, Bypass and round (nextMode). */
export function nextMode(m: Mode | string | undefined): Mode {
  return m === "ask" ? "auto" : m === "auto" ? "bypass" : "ask";
}

export function modeWord(m: Mode | string | undefined): string {
  return m === "auto" ? "Auto" : m === "bypass" ? "Bypass" : "Ask";
}

// ---------------------------------------------------------------- diffs

export interface DiffRow {
  kind: "add" | "remove" | "same" | "gap";
  /** Its line number (the old file's for a removed line). */
  n?: number;
  text: string;
  /** Changed words, as [start, end) offsets into text. */
  words?: [number, number][];
  /** A gap's hidden line count (0: not known). */
  hidden?: number;
  /** The row that makes the call ask (▸). */
  marked?: boolean;
}

const rowRE = /^([ +-])(\d+)(?: (.*))?$/;

/** The numbered form the engine sends (tools.PreviewChange): "+12 text",
 * "-12 text", " 12 text", " … " where a hunk begins. */
export function parseNumbered(diff: string): DiffRow[] {
  const rows: DiffRow[] = [];
  for (const line of diff.replace(/\r/g, "").split("\n")) {
    if (line.trim() === "…" || line.trim() === "...") {
      rows.push({ kind: "gap", text: "", hidden: 0 });
      continue;
    }
    const m = rowRE.exec(line);
    if (!m) {
      if (line !== "" || rows.length) rows.push({ kind: "same", text: line });
      continue;
    }
    rows.push({ kind: m[1] === "+" ? "add" : m[1] === "-" ? "remove" : "same", n: Number(m[2]), text: m[3] ?? "" });
  }
  // A gap's size from the numbers round it.
  for (let i = 0; i < rows.length; i++) {
    if (rows[i].kind !== "gap") continue;
    const before = lastNumber(rows, i - 1, -1);
    const after = lastNumber(rows, i + 1, 1);
    rows[i].hidden = before !== undefined && after !== undefined && after - before - 1 > 0 ? after - before - 1 : 0;
  }
  markWords(rows);
  return rows;
}

function lastNumber(rows: DiffRow[], from: number, step: number): number | undefined {
  for (let i = from; i >= 0 && i < rows.length; i += step) {
    const r = rows[i];
    if (r.kind === "gap") return undefined;
    if (r.n !== undefined && r.kind !== "remove") return r.n;
  }
  return undefined;
}

/** Word highlights: a run of removed lines paired, line for line, with the
 * run of added lines after it. */
export function markWords(rows: DiffRow[]): void {
  for (let i = 0; i < rows.length; ) {
    if (rows[i].kind !== "remove") {
      i++;
      continue;
    }
    let j = i;
    while (j < rows.length && rows[j].kind === "remove") j++;
    let k = j;
    while (k < rows.length && rows[k].kind === "add") k++;
    const pairs = Math.min(j - i, k - j);
    for (let p = 0; p < pairs; p++) {
      const [a, b] = wordChanges(rows[i + p].text, rows[j + p].text);
      if (a.length) rows[i + p].words = a;
      if (b.length) rows[j + p].words = b;
    }
    i = k;
  }
}

const tokenRE = /\w+|\s+|[^\w\s]/g;

/** The changed words of two lines, as ranges in each. */
export function wordChanges(a: string, b: string): [[number, number][], [number, number][]] {
  const ta = a.match(tokenRE) ?? [];
  const tb = b.match(tokenRE) ?? [];
  if (!ta.length || !tb.length) return [[], []];
  const keepA = new Array<boolean>(ta.length).fill(false);
  const keepB = new Array<boolean>(tb.length).fill(false);
  if (ta.length * tb.length <= 40000) {
    // Longest common subsequence of the tokens.
    const n = ta.length;
    const m = tb.length;
    const dp = new Uint16Array((n + 1) * (m + 1));
    for (let x = n - 1; x >= 0; x--) {
      for (let y = m - 1; y >= 0; y--) {
        dp[x * (m + 1) + y] = ta[x] === tb[y] ? dp[(x + 1) * (m + 1) + y + 1] + 1 : Math.max(dp[(x + 1) * (m + 1) + y], dp[x * (m + 1) + y + 1]);
      }
    }
    let x = 0;
    let y = 0;
    while (x < n && y < m) {
      if (ta[x] === tb[y]) {
        keepA[x++] = true;
        keepB[y++] = true;
      } else if (dp[(x + 1) * (m + 1) + y] >= dp[x * (m + 1) + y + 1]) x++;
      else y++;
    }
  } else {
    let p = 0;
    while (p < ta.length && p < tb.length && ta[p] === tb[p]) keepA[p] = keepB[p++] = true;
    let s = 0;
    while (s < ta.length - p && s < tb.length - p && ta[ta.length - 1 - s] === tb[tb.length - 1 - s]) {
      keepA[ta.length - 1 - s] = keepB[tb.length - 1 - s] = true;
      s++;
    }
  }
  // Nothing in common: the whole line changed, no word to light.
  if (!keepA.some(Boolean)) return [[], []];
  return [ranges(a, ta, keepA), ranges(b, tb, keepB)];
}

function ranges(text: string, tokens: string[], keep: boolean[]): [number, number][] {
  const out: [number, number][] = [];
  let at = 0;
  for (let i = 0; i < tokens.length; i++) {
    const end = at + tokens[i].length;
    if (!keep[i] && tokens[i].trim() !== "") {
      const last = out[out.length - 1];
      // A changed word joins the one before it across spaces between them.
      if (last && /^\s*$/.test(text.slice(last[1], at))) last[1] = end;
      else out.push([at, end]);
    }
    at = end;
  }
  return out;
}

/** Text cut into plain and lit pieces by ranges. */
export function litPieces(text: string, words: [number, number][] | undefined): { text: string; lit: boolean }[] {
  if (!words?.length) return [{ text, lit: false }];
  const out: { text: string; lit: boolean }[] = [];
  let at = 0;
  for (const [s, e] of words) {
    if (s > at) out.push({ text: text.slice(at, s), lit: false });
    out.push({ text: text.slice(s, e), lit: true });
    at = e;
  }
  if (at < text.length) out.push({ text: text.slice(at), lit: false });
  return out;
}

/** The row a change's preview marks: its first changed line. */
export function markFirstChange(rows: DiffRow[]): number {
  return rows.findIndex((r) => r.kind === "add" || r.kind === "remove");
}

/** The preview cut to about max rows: the first rows, the marked row with
 * one each side, the last rows; each run left out becomes one "… N lines"
 * row (a run of one shows its row instead). */
export function cutRows(rows: DiffRow[], mark: number, max = 12): DiffRow[] {
  if (rows.length <= max) return rows;
  const keep = new Array<boolean>(rows.length).fill(false);
  const head = 4;
  const tail = 3;
  for (let i = 0; i < Math.min(head, rows.length); i++) keep[i] = true;
  for (let i = Math.max(0, rows.length - tail); i < rows.length; i++) keep[i] = true;
  if (mark >= 0) for (let i = Math.max(0, mark - 1); i <= Math.min(rows.length - 1, mark + 1); i++) keep[i] = true;
  // Fill what is left of the budget from the marked row on, then the top.
  let kept = keep.filter(Boolean).length;
  for (let i = Math.max(0, mark); i < rows.length && kept < max - 1; i++) if (!keep[i]) (keep[i] = true), kept++;
  for (let i = 0; i < rows.length && kept < max - 1; i++) if (!keep[i]) (keep[i] = true), kept++;
  const out: DiffRow[] = [];
  for (let i = 0; i < rows.length; ) {
    if (keep[i]) {
      out.push(rows[i++]);
      continue;
    }
    let j = i;
    while (j < rows.length && !keep[j]) j++;
    if (j - i === 1 && rows[i].kind !== "gap") out.push(rows[i]);
    else {
      let hidden = 0;
      for (let k = i; k < j; k++) hidden += rows[k].kind === "gap" ? rows[k].hidden || 0 : 1;
      out.push({ kind: "gap", text: "", hidden });
    }
    i = j;
  }
  return out;
}

// ---------------------------------------------------------------- questions

export interface QuestionParts {
  /** "KYRO ASKS · PLAN" */
  caption: string;
  /** The question's first line. */
  question: string;
  /** What follows it: a plan's review note, more words. */
  note: string;
  /** A plan's file, from "Approve this plan (…)?". */
  path: string;
  /** What Esc does, in the footer's words. */
  esc: string;
  /** Plan, Goal, Checks, Workflow, Storage… ("" for none). */
  header: string;
}

export function questionParts(f: QuestionFields): QuestionParts {
  const header = (f.header ?? "").trim();
  const text = (f.text ?? "").replace(/\r/g, "");
  const nl = text.indexOf("\n");
  const question = (nl < 0 ? text : text.slice(0, nl)).trim();
  const note = nl < 0 ? "" : text.slice(nl + 1).trim();
  const path = /\(([^()]+)\)\?\s*$/.exec(question)?.[1] ?? "";
  return { caption: header ? "KYRO ASKS · " + header.toUpperCase() : "KYRO ASKS", question, note, path, esc: escWords(header, !!f.options?.length), header };
}

function escWords(header: string, options: boolean): string {
  switch (header.toLowerCase()) {
    case "plan":
      return "Esc sends it back unanswered";
    case "checks":
      return "Esc keeps them";
    case "goal":
      return "Esc leaves them unagreed";
  }
  return options ? "Esc skip" : "Esc skips it";
}

/** The row chosen first: the recommended one, else the first. */
export function firstChoice(f: QuestionFields): number {
  const i = f.options?.findIndex((o) => o.recommended) ?? -1;
  return i >= 0 ? i : 0;
}

// ---------------------------------------------------------------- pickers

export type PickerKind = "trust" | "fork" | "signin" | "replace-goal" | "picker";

export function pickerKind(f: PickerFields): PickerKind {
  const t = (f.title ?? "").trimStart();
  if (t.startsWith("Do you trust the files in this folder?")) return "trust";
  if (t.startsWith("Fork a new session from where?")) return "fork";
  if (t.startsWith("Sign in to your Kyro console") || t.startsWith("Sign in to the MCP server ")) return "signin";
  if (t.startsWith(replaceGoalLead) && t.endsWith(replaceGoalAsk)) return "replace-goal";
  return "picker";
}

/** Whether an open prompt is Kyro asking the user (a permission, a
 * question, the folder's trust when a session opens), which the title bar
 * and the rail call "Needs you", as the engine's own title part does; a
 * picker or a field the user opened (fork, rewind, Bench, a setting's
 * values, a key) is not. */
export function kyroAsks(p: Item | undefined): boolean {
  if (!p) return false;
  if (p.kind === "permission" || p.kind === "question") return true;
  return p.kind === "picker" && pickerKind(p.fields as PickerFields) === "trust";
}

// The engine's question when /goal comes with a goal still set (goal.go
// newGoal): "A goal is set already: <goal>. Replace it with this one?"
const replaceGoalLead = "A goal is set already: ";
const replaceGoalAsk = " Replace it with this one?";

/** The goal set now and the two answers of that question. */
export function replaceGoalParts(f: PickerFields): { goal: string; replace?: string; keep?: string } {
  const t = (f.title ?? "").trim();
  const goal = t.slice(replaceGoalLead.length, t.length - replaceGoalAsk.length).trim().replace(/\.$/, "");
  const id = (label: string) => f.options?.find((o) => o.label === label)?.id;
  return { goal, replace: id("Replace it"), keep: id("Keep the current goal") };
}

/** A sign-in wait's parts (signin.go waitSignIn, mcpsignin.go mcpWaitSignIn):
 * the Kyro console's code and address, or an MCP server's name and page. */
export interface SignInParts {
  kind: "kyro" | "mcp";
  /** "Sign in to your Kyro console", "Sign in to github". */
  title: string;
  code: string;
  address: string;
  /** The address that fills the code in, when the console gives one. */
  direct: string;
  /** The MCP server's name and the site its page is on. */
  server: string;
  host: string;
  /** What to do on the page. */
  how: string;
  /** "the code works for 9 min" */
  expires: string;
  /** A line the wait says (could not open the browser, an address not used). */
  note: string;
}

export function signInParts(title: string): SignInParts {
  const lines = title.replace(/\r/g, "").split("\n").map((l) => l.replace(/[│╭╮╰╯─┌┐└┘|]/g, "").trim());
  const first = lines[0] ?? "";
  const mcp = /^Sign in to the MCP server (.+)$/.exec(first);
  const out: SignInParts = { kind: mcp ? "mcp" : "kyro", title: mcp ? "Sign in to " + mcp[1] : first, code: "", address: "", direct: "", server: mcp?.[1] ?? "", host: "", how: "", expires: "", note: "" };
  for (const l of lines.slice(1)) {
    if (!l) continue;
    let m: RegExpExecArray | null;
    if ((m = /^Code\s+(\S.*)$/.exec(l))) out.code = m[1];
    else if ((m = /^Address\s+(\S+)$/.exec(l))) out.address = m[1];
    else if ((m = /^Direct\s+(\S+)$/.exec(l))) out.direct = m[1];
    else if ((m = /^The page is on (\S+)$/.exec(l))) out.host = m[1];
    else if (/^\S?\s*Waiting for you to/.test(l)) out.expires = /· (the code works for .+)$/.exec(l)?.[1] ?? "";
    else if (/^https?:\/\//.test(l)) out.address ||= l;
    else if (/^(Open the address|The page is open)/.test(l)) out.how = l;
    else if (out.how) out.note = l;
  }
  return out;
}

/** The trust question's parts (onboard.go trustPicker): the question, the
 * folder, its paragraphs and the warning for a home or disk folder. */
export function trustParts(title: string): { question: string; folder: string; paragraphs: string[]; warning: string } {
  const lines = title.replace(/\r/g, "").split("\n");
  const question = (lines[0] ?? "").trim();
  const folder = (lines[1] ?? "").trim();
  const paragraphs: string[] = [];
  let warning = "";
  for (const raw of lines.slice(2)) {
    const l = raw.trim();
    if (!l) continue;
    if (l.startsWith("! ")) warning = l.slice(2).replace("Better to start Kyro inside a project folder.", "Better to open a project folder.");
    else paragraphs.push(l);
  }
  return { question, folder, paragraphs, warning };
}

/** Which of the trust picker's rows says yes (its label), and which no. */
export function trustOptions(f: PickerFields): { yes?: string; no?: string } {
  const yes = f.options.find((o) => /^yes/i.test(o.label))?.id;
  const no = f.options.find((o) => /^no/i.test(o.label))?.id;
  return { yes, no };
}

/** The folder trust question answered no: the engine closes the session then. */
export function trustDeclined(items: Item[]): boolean {
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.kind !== "picker") continue;
    const f = it.fields as PickerFields;
    if (pickerKind(f) !== "trust") continue;
    const id = f.resolved?.option_id;
    return !!id && id === trustOptions(f).no;
  }
  return false;
}

/** A fork row in the dialog's words. */
export function forkRow(label: string, description = ""): { title: string; sub: string } {
  if (/^all of it$/i.test(label.trim())) return { title: "All of it", sub: "The whole conversation, up to now." };
  const m = /^Before (.+)$/.exec(label.trim());
  if (m) return { title: "Before “" + m[1] + "”", sub: (description ? "Sent " + atWords(description) + " · " : "") + "the message comes back into the new session’s box." };
  return { title: label, sub: description };
}

function atWords(when: string): string {
  return /^\d/.test(when) ? "at " + when : when;
}

/** A picker title's first line, and the lines under it. */
export function titleLines(title: string): { title: string; more: string[] } {
  const lines = (title ?? "").replace(/\r/g, "").split("\n");
  return { title: (lines[0] ?? "").trim(), more: lines.slice(1).map((l) => l.trim()).filter(Boolean) };
}

/** Rows that match typed words: every word in the label or description. */
export function filterRows<T extends { label: string; description?: string; group?: string }>(rows: T[], query: string): T[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return rows;
  return rows.filter((r) => {
    const hay = (r.label + " " + (r.description ?? "") + " " + (r.group ?? "")).toLowerCase();
    return words.every((w) => hay.includes(w));
  });
}

// ---------------------------------------------------------------- fields

export function fieldParts(f: FieldFields): { label: string; hint: string; masked: boolean } {
  return { label: (f.label ?? "").trim(), hint: (f.hint ?? "").trim(), masked: !!f.mask };
}

// ---------------------------------------------------------------- resolved prompts

/** How a prompt in the conversation was answered, in a line. */
export function resolvedWords(it: Item): { mark: "yes" | "no" | "skip"; text: string } | undefined {
  const f = it.fields as { resolved?: { by: string; option_id?: string; text?: string; label?: string; dismissed?: boolean }; header?: string; options?: { id: string; label: string }[]; label?: string; mask?: boolean };
  const r = f.resolved;
  if (!r) return undefined;
  if (r.by === "cancelled") return { mark: "skip", text: "Closed without an answer" };
  // a picker or a field the user opened and closed (rewind, fork, Bench, a
  // setting's values) leaves no line: only what Kyro asked says Skipped
  if (r.dismissed && (it.kind === "picker" || it.kind === "field")) return undefined;
  if (r.dismissed) return { mark: "skip", text: it.kind === "permission" ? "Declined" : "Skipped" };
  const label = r.label || f.options?.find((o) => o.id === r.option_id)?.label || "";
  switch (it.kind) {
    case "permission":
      if (r.option_id === "no") return { mark: "no", text: r.text ? "Declined: " + r.text : "Declined" };
      return { mark: "yes", text: "Allowed: " + (label || "yes") };
    case "question":
      if (r.option_id) return { mark: "yes", text: ((f.header ?? "").toLowerCase() === "goal" ? "You agreed: " : "You answered: ") + label };
      return { mark: "yes", text: "You answered: " + (r.text ?? "") };
    case "field":
      return { mark: "yes", text: f.mask ? (f.label ?? "Key") + ": saved" : (f.label ? f.label + ": " : "") + (r.text ?? "") };
    case "picker": {
      // the trust question in the dialog's own words, not the engine's rows
      const pf = it.fields as PickerFields;
      if (pickerKind(pf) === "trust") {
        const t = trustOptions(pf);
        if (r.option_id && r.option_id === t.no) return { mark: "no", text: "Did not trust this folder" };
        if (r.option_id && r.option_id === t.yes) return { mark: "yes", text: "Trusted this folder" };
      }
      // quoted, so a choice that reads as a phrase stays one: Chose “Type your own prompt”
      return { mark: "yes", text: label ? `Chose “${label}”` : "Chosen" };
    }
  }
  return undefined;
}

// ---------------------------------------------------------------- documents

export interface PlanSection {
  name: string;
  body: string;
}

/** A plan in the engine's shape (# Title; ## Goal; ## Facts and decisions …):
 * the title and its sections, or undefined when it is not one. */
export function planSections(md: string): { title: string; sections: PlanSection[] } | undefined {
  const lines = md.replace(/\r/g, "").split("\n");
  let title = "";
  const sections: PlanSection[] = [];
  let cur: PlanSection | undefined;
  let fence = false;
  for (const line of lines) {
    if (/^```/.test(line)) fence = !fence;
    if (!fence && /^# /.test(line) && !title && !sections.length) {
      title = line.slice(2).trim();
      continue;
    }
    if (!fence && /^## /.test(line)) {
      cur = { name: line.slice(3).trim(), body: "" };
      sections.push(cur);
      continue;
    }
    if (cur) cur.body += line + "\n";
    else if (line.trim() && title) return undefined; // words between the title and the first section
  }
  if (sections.length < 2) return undefined;
  sections.forEach((s) => (s.body = s.body.trim()));
  return { title, sections };
}

/** A goal's criteria as the goal tool shows them ("Goal: …" then
 * "1. `check`: what it proves"). */
export function goalDoc(md: string): { goal: string; criteria: { check: string; proves: string }[] } | undefined {
  const lines = md.replace(/\r/g, "").split("\n");
  const first = lines.findIndex((l) => l.trim());
  if (first < 0 || !/^goal:/i.test(lines[first].trim())) return undefined;
  const goal = lines[first].trim().replace(/^goal:\s*/i, "");
  const criteria: { check: string; proves: string }[] = [];
  for (const l of lines.slice(first + 1)) {
    const m = /^\s*\d+\.\s+`([^`]+)`:?\s*(.*)$/.exec(l);
    if (m) criteria.push({ check: m[1], proves: m[2].trim() });
  }
  return { goal, criteria };
}

/** A change of checks as the workflow shows it (## Now / ## Proposed). */
export function checksDoc(md: string): { now: string[]; proposed: string[] } | undefined {
  const now: string[] = [];
  const proposed: string[] = [];
  let into: string[] | undefined;
  for (const l of md.replace(/\r/g, "").split("\n")) {
    if (/^##\s+now/i.test(l)) into = now;
    else if (/^##\s+proposed/i.test(l)) into = proposed;
    else if (into && /^\s*[-*]\s+/.test(l)) into.push(l.replace(/^\s*[-*]\s+/, "").replace(/^`(.*)`$/, "$1"));
  }
  return now.length || proposed.length ? { now, proposed } : undefined;
}

// ---------------------------------------------------------------- a small, safe Markdown

export type Inline = { t: "text" | "code" | "b" | "i" | "link"; text: string; href?: string };
export type Block =
  | { t: "h"; level: number; text: Inline[] }
  | { t: "p"; text: Inline[] }
  | { t: "ul" | "ol"; items: Inline[][]; start?: number }
  | { t: "code"; text: string }
  | { t: "quote"; text: Inline[] }
  | { t: "rule" };

/** The text of a document that is one code block and nothing else, else undefined: an import's preview (what its hooks
 * and servers run), which the engine sends so to be drawn as written, a * or a [x](y) in a command as it runs. */
export function verbatimDoc(md: string): string | undefined {
  const b = mdBlocks(md.trim());
  return b.length === 1 && b[0].t === "code" ? b[0].text : undefined;
}

/** Markdown blocks: headings, paragraphs, lists, code, quotes, rules. Never
 * raw HTML: every piece is text the components draw as text. */
export function mdBlocks(md: string): Block[] {
  const out: Block[] = [];
  const lines = md.replace(/\r/g, "").split("\n");
  let para: string[] = [];
  const flush = () => {
    if (para.length) out.push({ t: "p", text: inline(para.join(" ")) });
    para = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i];
    // A fence (``` or ~~~, or longer) ends only at a line of the same mark, at least as long, with nothing after it,
    // as CommonMark and the console read it: inside a longer fence a line starting with ``` is text.
    const fence = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(l);
    if (fence && !(fence[1][0] === "`" && fence[2].includes("`"))) {
      flush();
      const end = new RegExp(`^ {0,3}${fence[1][0]}{${fence[1].length},}\\s*$`);
      const code: string[] = [];
      for (i++; i < lines.length && !end.test(lines[i]); i++) code.push(lines[i]);
      out.push({ t: "code", text: code.join("\n") });
      continue;
    }
    const h = /^(#{1,6})\s+(.*)$/.exec(l);
    if (h) {
      flush();
      out.push({ t: "h", level: h[1].length, text: inline(h[2].trim()) });
      continue;
    }
    if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(l)) {
      flush();
      out.push({ t: "rule" });
      continue;
    }
    const li = /^\s*([-*+]|\d+[.)])\s+(.*)$/.exec(l);
    if (li) {
      flush();
      const ordered = /\d/.test(li[1]);
      const kind = ordered ? "ol" : "ul";
      const last = out[out.length - 1];
      if (last && last.t === kind) last.items.push(inline(li[2]));
      else out.push(ordered ? { t: "ol", items: [inline(li[2])], start: parseInt(li[1], 10) || 1 } : { t: "ul", items: [inline(li[2])] });
      continue;
    }
    if (/^>\s?/.test(l)) {
      flush();
      out.push({ t: "quote", text: inline(l.replace(/^>\s?/, "")) });
      continue;
    }
    if (!l.trim()) {
      flush();
      continue;
    }
    // A wrapped list item goes on in the item.
    const last = out[out.length - 1];
    if (!para.length && last && (last.t === "ul" || last.t === "ol") && /^\s{2,}\S/.test(l)) {
      last.items[last.items.length - 1].push({ t: "text", text: " " }, ...inline(l.trim()));
      continue;
    }
    para.push(l.trim());
  }
  flush();
  return out;
}

const inlineRE = /`([^`]+)`|\*\*([^*]+)\*\*|__([^_]+)__|\*([^*\s][^*]*)\*|\[([^\]]+)\]\(([^)\s]+)\)/g;

export function inline(text: string): Inline[] {
  const out: Inline[] = [];
  let at = 0;
  for (const m of text.matchAll(inlineRE)) {
    if (m.index! > at) out.push({ t: "text", text: text.slice(at, m.index) });
    if (m[1] !== undefined) out.push({ t: "code", text: m[1] });
    else if (m[2] !== undefined || m[3] !== undefined) out.push({ t: "b", text: m[2] ?? m[3] });
    else if (m[4] !== undefined) out.push({ t: "i", text: m[4] });
    else out.push({ t: "link", text: m[5], href: m[6] });
    at = m.index! + m[0].length;
  }
  if (at < text.length) out.push({ t: "text", text: text.slice(at) });
  return out;
}

// ---------------------------------------------------------------- the window title

/** The title bar's state word (design spec 1): Working, Needs you, Done, or
 * nothing while idle. */
export function titleWords(t: DesktopPart["title"] | undefined, status?: string): { word: string; tone: "work" | "needs" | "done" | ""; phase: string } {
  const state = t?.state ?? (status === "waiting" ? "needs_you" : status === "working" ? "working" : "idle");
  switch (state) {
    case "working":
      return { word: "Working", tone: "work", phase: t?.phase ?? "" };
    case "needs_you":
      return { word: "Needs you", tone: "needs", phase: "" };
    case "done":
      return { word: "Done", tone: "done", phase: "" };
  }
  return { word: "", tone: "", phase: "" };
}

// ---------------------------------------------------------------- notices

export interface NoticeLook {
  quiet: boolean;
  icon: "info" | "check" | "warn" | "close" | "bench" | "target" | "sparkle" | "lock" | "";
  tone: "info" | "ok" | "warn" | "bad" | "limit" | "goal";
  /** Its lines drawn as lines (the checklist's block), not run together. */
  lines?: boolean;
}

/** A notice's look (design spec 4, notice line): its level's icon and
 * colour; mode changes, Bypass lines and carry-on lines are quiet. */
// A setting changed (design spec 4, quiet lines "mode changes"): the mode,
// the reasoning effort, Ultracode, Filters, subagents, the models, plan
// review. The engine says them at ok or info with no tag of their own.
const settingSaid = /^(?:(?:Ask|Auto|Bypass|Plan)(?: mode)?: |Reasoning effort: |Ultracode (?:on|off)\b|Filters (?:on|off)\b|Subagents(?: at once)?: |Model: |Vision model: |Subagent model: |Review plans\b)/;

export function noticeLook(level: string, tag = "", text = ""): NoticeLook {
  if (tag === "goal") return { quiet: false, icon: "target", tone: "goal" };
  const cl = checklistLook(text);
  if (cl) return cl;
  if (tag === "bypass" || tag === "carry_on" || tag === "mode") return { quiet: true, icon: "", tone: "info" };
  if ((level === "ok" || level === "info" || !level) && !tag && settingSaid.test(text.trim())) return { quiet: true, icon: "", tone: "info" };
  switch (level) {
    case "ok":
      return { quiet: false, icon: "check", tone: "ok" };
    case "warn":
      return { quiet: false, icon: "warn", tone: "warn" };
    case "error":
      return { quiet: false, icon: "close", tone: "bad" };
    case "limit":
      return { quiet: false, icon: "bench", tone: "limit" };
  }
  return { quiet: false, icon: "info", tone: "info" };
}

// The locked checklist's lines (internal/agent/checklist.go), with its
// lock: Kyro's own count that ends a reply (checklist.Render(Block): ok
// when every must item it can check is proven and nothing is open, blocked
// or reopened; else warn, line by line), the list Kyro locked by itself,
// the hold while items are open, the audit starting.
function checklistLook(text: string): NoticeLook | undefined {
  const t = text.trimStart();
  if (t.startsWith("Checklist (Kyro):")) {
    const all = /^Checklist \(Kyro\): (all \d+ must items proven|the \d+ must items Kyro can check are proven)/.test(t);
    const open = /\b(Not proven|Blocked|Audit):/.test(t);
    return { quiet: false, icon: "lock", tone: all && !open ? "ok" : "warn", lines: true };
  }
  if (/^(Checklist locked by Kyro\b|The locked checklist is not done\b|A fresh auditor is checking the locked checklist\b)/.test(t)) return { quiet: false, icon: "lock", tone: "info" };
  return undefined;
}

// ---------------------------------------------------------------- small helpers

export function str(v: unknown): string {
  return typeof v === "string" ? v : "";
}

export function normSpace(s: string): string {
  return s.split(/\s+/).filter(Boolean).join(" ");
}

/** The end of a text, at most n characters, "…" first when cut. */
export function tail(s: string, n: number): string {
  const flat = s.replace(/\s*\n\s*/g, " ");
  return flat.length > n ? "…" + flat.slice(flat.length - n) : flat;
}

/** A plural: "1 line", "3 lines". */
export function plural(n: number, one: string, many: string): string {
  return `${n.toLocaleString("en-GB")} ${n === 1 ? one : many}`;
}

/** A path cut after each separator (a backslash or a slash), so it wraps
 * at them: drawn with a <wbr> between the pieces. */
export function pathBreaks(path: string): string[] {
  return path.split(/(?<=[\\/])/).filter(Boolean);
}

/** The folder's last part: "kyro-console". */
export function baseName(path: string): string {
  return path.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || path;
}
