// Mock data for the locked checklist (docs/checklist.md): a big build's
// list as the core's desktop part carries it (internal/tui/
// desktop_checklist.go), the plan box that shows it before the lock, and
// the block Kyro ends a reply with. Send one of these words in a mock
// session:
//
//   checklist       the list at work: proven, changed since, failed, blocked, for you
//   checklist done  every must item proven, a fresh audit agreed
//   checklist plan  the plan box with the list that approving locks

import type { DesktopChecklist, DesktopChecklistItem } from "../../../lib/contract";
import type { MockCore, Scenario } from "../../../lib/backend/mock/core";

const ask = "Build me a full website with a dashboard admin etc for a bike rental shop: bookings, log-in for the owner, and the admin manages bikes and bookings.";

type Row = [id: string, text: string, kind: string, proof: string, asked: boolean, cmd?: string];

const must: Row[] = [
  ["BOOK.make", "A visitor books a bike for a day and gets a booking number", "cmd", "test", true, "npm test -- booking"],
  ["BOOK.clash", "Two bookings of one bike on the same day are refused", "cmd", "test", true, "npm test -- clash"],
  ["ADM.bikes", "The owner adds, edits and removes bikes in the admin", "run", "test or pictures after acting", true],
  ["ADM.book", "The owner sees, moves and cancels bookings in the admin", "run", "test or pictures after acting", true],
  ["AUTH.flows", "The owner logs in and out; log-out ends the session on the server", "run", "test or pictures after acting", true],
  ["AUTH.hash", "Passwords are hashed with Argon2id or bcrypt", "cmd", "test", false, "npm test -- auth-hash"],
  ["AUTH.session", "The session cookie is HttpOnly, Secure and SameSite, and times out", "cmd", "test", false, "npm test -- session"],
  ["AUTH.authz", "Every admin route checks rights on the server, denied by default", "cmd", "test", false, "npm test -- authz"],
  ["AUTH.reset", "A way back in after a lost password, once only", "run", "test or pictures after acting", false],
  ["ADM.first", "The first admin comes from a seed command, never a default password", "cmd", "test", false, "npm run seed -- --check"],
  ["DATA.backup", "The bookings database is backed up nightly and restores", "cmd", "test", false, "npm run backup -- --verify"],
  ["UI.look", "Every page pictured whole, wide and narrow, light and dark, and reviewed", "shot", "pictures, wide and narrow", false],
  ["UI.errors", "A 404 page and an error page with no stack trace and a way home", "run", "test or pictures after acting", false],
  ["U.run", "The README says how to install, run and test it, and those commands work", "cmd", "test", false, "npm ci && npm test"],
  ["O.bootme", "It comes back after a reboot of this computer", "user", "for you to check", false],
];

const nice: Row[] = [
  ["UI.themes", "Light and dark themes", "shot", "pictures, wide and narrow", false],
  ["UI.meta", "Page titles and a favicon", "run", "test or pictures after acting", false],
  ["U.ci", "A CI config and a formatter config", "code", "file and line", false],
];

function item(r: Row, isMust: boolean, o: Partial<DesktopChecklistItem> = {}): DesktopChecklistItem {
  const [id, text, kind, proof, asked, cmd] = r;
  return { id, text, must: isMust, asked, kind, proof, status: kind === "user" ? "for you" : "open", ...(cmd ? { cmd } : {}), ...o };
}

/** The list at work (done: every must item proven and the audit agreed). */
export function checklistAtWork(done = false): DesktopChecklist {
  const at = new Date(Date.now() - 60_000).toISOString();
  const proven = (ev: string): Partial<DesktopChecklistItem> => ({ status: "proven", evidence: ev, at });
  const state: Record<string, Partial<DesktopChecklistItem>> = done
    ? {}
    : {
        "BOOK.make": proven("`npm test -- booking` passed"),
        "BOOK.clash": proven("`npm test -- clash` passed"),
        "ADM.bikes": proven("pictures #4 #5"),
        "AUTH.flows": proven("`npm test -- login` passed"),
        "AUTH.hash": proven("`npm test -- auth-hash` passed"),
        "ADM.first": proven("`npm run seed -- --check` passed"),
        "AUTH.session": { status: "stale" },
        "AUTH.authz": { why: "failed" },
        "DATA.backup": { status: "blocked", why: "needs the shop's NAS, which this computer cannot reach" },
        "AUTH.reset": { why: "not researched (no web here)" },
      };
  const items = [
    ...must.map((r) => {
      const base = item(r, true);
      if (done && base.status !== "for you") return { ...base, ...proven(r[5] ? "`" + r[5] + "` passed" : r[2] === "shot" ? "pictures #9 #10 #11 #12" : "src/" + r[0].toLowerCase().replace(".", "/") + ".js:12") };
      return { ...base, ...(state[r[0]] ?? {}) };
    }),
    ...nice.map((r) => item(r, false, done && r[0] === "UI.themes" ? proven("pictures #9 #10") : {})),
  ];
  const mustItems = items.filter((i) => i.must);
  const count = (s: string) => mustItems.filter((i) => i.status === s).length;
  const c = { must: mustItems.length, proven: count("proven"), open: count("open"), stale: count("stale"), blocked: count("blocked"), skipped: count("skipped"), for_you: count("for you"), nice: nice.length, left_out: 1 };
  const next = mustItems.find((i) => i.status === "open" || i.status === "stale");
  const line = [`${c.proven}/${c.must - c.for_you} must`, ...(c.blocked ? [`${c.blocked} blocked`] : []), ...(c.for_you ? [`${c.for_you} for you`] : []), next ? "next " + next.id : "done"].join(" · ");
  return {
    line,
    locked: true,
    active: true,
    done,
    by: "you",
    plan: ".kyro/plans/bike-rental.md",
    reviewed: "a fresh reviewer",
    ...(done ? { audit: "passed" } : {}),
    counts: c,
    items,
    left_out: [{ id: "AUTH.mail", why: "no email: the owner resets passwords from the admin" }],
    notes: ["Assumed: one shop, one owner account", "Kyro added: DATA.backup (bookings are the shop's data)"],
  };
}

const planMd = `# Bike rental site with an owner's admin

## Goal
A public site where visitors book bikes by the day, and an admin where the owner manages bikes and bookings.

## Facts and decisions
Node 22 with Express and SQLite (your answer). One owner account; no public sign-up.

## Changes
\`src/server.js\`, \`src/routes/*.js\`, \`src/db.js\` (new), \`views/*.html\`, \`public/site.css\`, \`test/*.test.js\`.

## Checks
- \`npm test\`: the unit tests pass
- \`npm run lint\`: no lint errors

## Checklist (locked when you approve the plan)
15 must · 3 nice · 1 left out
Asked
- BOOK.make  A visitor books a bike for a day and gets a booking number · test: \`npm test -- booking\`
- BOOK.clash  Two bookings of one bike on the same day are refused · test: \`npm test -- clash\`
- ADM.bikes  The owner adds, edits and removes bikes in the admin · test or pictures after acting
- ADM.book  The owner sees, moves and cancels bookings in the admin · test or pictures after acting
- AUTH.flows  The owner logs in and out; log-out ends the session on the server · test or pictures after acting
Needed
- AUTH.hash  Passwords are hashed with Argon2id or bcrypt · test: \`npm test -- auth-hash\`
- AUTH.session  The session cookie is HttpOnly, Secure and SameSite, and times out · test: \`npm test -- session\`
- AUTH.authz  Every admin route checks rights on the server, denied by default · test: \`npm test -- authz\`
- AUTH.reset  A way back in after a lost password, once only · test or pictures after acting
- ADM.first  The first admin comes from a seed command, never a default password · test: \`npm run seed -- --check\`
- DATA.backup  The bookings database is backed up nightly and restores · test: \`npm run backup -- --verify\`
- UI.look  Every page pictured whole, wide and narrow, light and dark, and reviewed · pictures, wide and narrow
- UI.errors  A 404 page and an error page with no stack trace and a way home · test or pictures after acting
- U.run  The README says how to install, run and test it, and those commands work · test: \`npm ci && npm test\`
- O.bootme  It comes back after a reboot of this computer · for you to check
Nice: UI.themes, UI.meta, U.ci
Left out: AUTH.mail (no email: the owner resets passwords from the admin)
Assumed: one shop, one owner account
Checked for what is missing by a fresh reviewer.

## Risks
Two owners booking at once; the SQLite file on a slow disk.`;

const blockOpen =
  "Checklist (Kyro): 6 of 14 must items proven after the last change. 1 for you to check.\nNot proven: ADM.book, AUTH.session, AUTH.authz (failed), AUTH.reset, UI.look, UI.errors, U.run. Blocked: DATA.backup (needs the shop's NAS, which this computer cannot reach). For you to check: O.bootme. Not researched (no web here): AUTH.reset.\nAssumed: one shop, one owner account";
const blockDone = "Checklist (Kyro): the 14 must items Kyro can check are proven after the last change; 1 for you to check.\nFor you to check: O.bootme.";

function setChecklist(core: MockCore, list: DesktopChecklist | undefined, working: boolean): void {
  core.setState({
    status: { ...core.state.status, state: working ? "working" : "idle", logo: working ? "working" : "idle" },
    desktop: { ...core.state.desktop, checklist: list, title: { state: working ? "working" : "idle", ...(working ? { phase: "Build" } : {}) } },
  });
}

/** The session of a big build at work with its locked checklist (done: all proven). */
export function fillChecklist(core: MockCore, done = false): void {
  const now = Date.now();
  core.add("user_message", { text: ask, from: "terminal", turn: 1 });
  core.add("workflow", {
    view: "work",
    goal: "Bike rental site with an owner's admin",
    state: done ? "finished" : "running",
    phase: done ? "final_checks" : "review",
    started_at: now - 1_900_000,
    plan_file: ".kyro/plans/bike-rental.md",
    checks: ["npm test", "npm run lint"],
    phases: [
      { name: "build", state: "done", started_at: now - 1_900_000, ended_at: now - 900_000, took_ms: 1_000_000, result: "the site and the admin; 31 tests" },
      { name: "critique", state: "done", started_at: now - 900_000, ended_at: now - 700_000, took_ms: 200_000, result: "5 proposals" },
      { name: "review", state: done ? "done" : "running", started_at: now - 700_000, ...(done ? { ended_at: now - 300_000, took_ms: 400_000 } : {}) },
      { name: "fix", state: done ? "done" : "todo", ...(done ? { took_ms: 200_000 } : {}) },
      { name: "final_checks", state: done ? "done" : "todo", ...(done ? { took_ms: 60_000 } : {}) },
    ],
  });
  core.add("assistant_message", { done: true, text: done ? "The site and the admin are built and checked. Start it with `npm start`; the owner's account comes from `npm run seed`." : "The booking flow and the bike admin work. The rights check on the admin routes fails one test; I am fixing it next.", turn: 1 });
  core.add("turn_end", { outcome: "done", checks: done ? "passed" : "failed", tool_calls: 48, duration_ms: 1_820_000, evidence: done ? ["npm test passed", "npm run lint passed"] : ["npm test: 1 failing"], changed: [{ path: "src/routes/admin.js", added: 140, removed: 0, binary: false }] });
  core.add("notice", { text: done ? blockDone : blockOpen, level: "info" });
  setChecklist(core, checklistAtWork(done), !done);
}

/** The plan box with the list that approving locks (tools/plans.go: U1 under the question). */
export function askChecklistPlan(core: MockCore): void {
  core.add("user_message", { text: ask, from: "terminal", turn: 1 });
  const doc = core.add("document", { header: "Plan", text: planMd });
  core.add("question", {
    header: "Plan",
    document: doc,
    allow_text: true,
    text_max: 4000,
    text_label: "Change it",
    placeholder: "say what to change",
    text: "Approve this plan (.kyro/plans/bike-rental.md)?\nA fresh reviewer read this plan: 1 point fixed.\nApproving also locks its checklist: 15 must items that Kyro will not call done until each is proven. To add, remove or move an item, choose Change it.",
    options: [
      { id: "o0", label: "Build it with a workflow", description: "build, critique, review, fix, final checks; for bigger work", recommended: true },
      { id: "o1", label: "Build it now", description: "no workflow; for small work" },
      { id: "o2", label: "Keep it for later", description: "approved as it is; /build builds it" },
    ],
  });
}

/** "checklist", "checklist done", "checklist plan" in a mock session; /checklist off drops the list. */
export const panelChecklistScenario: Scenario = async ({ core, cmd }) => {
  if (cmd.type === "run_command" && cmd.name === "checklist" && (cmd.args ?? "").trim() === "off") {
    const had = !!core.state.desktop.checklist;
    setChecklist(core, undefined, false);
    core.add("notice", { text: had ? "Checklist dropped: Kyro no longer holds the work to it." : "No checklist to drop.", level: had ? "ok" : "info" });
    core.ack(cmd, { status: "accepted", what: "ran" });
    return true;
  }
  if (cmd.type !== "send_message") return false;
  const word = cmd.text.trim().toLowerCase();
  if (word !== "checklist" && word !== "checklist done" && word !== "checklist plan") return false;
  core.ack(cmd, { status: "accepted", what: "started" });
  if (word === "checklist plan") askChecklistPlan(core);
  else fillChecklist(core, word === "checklist done");
  return true;
};
