// What only the user decides, in the real window (boards Plan, Goal,
// Dialogs' KYRO ASKS cards): ask_user with its options, the Recommended
// one, its own answer and Esc; a question with no options; /plan's plan
// and its approval card with each of its four answers and Esc; /goal's
// criteria agreed or sent back, the goal carried on by Kyro until its
// criteria pass and met, paused, replaced and cleared. Each answer is
// checked where it lands: what the model was told, the goal's state.

import { existsSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";

const model = { id: "fake-model", context: 131072, reasoning: true, loaded: true };

const colour = { question: "Which colour should the button be?", header: "Colour", options: [{ label: "Red", description: "Loud" }, { label: "Blue", description: "Calm", recommended: true }] };

const questions: Script = {
  models: [model],
  turns: [
    { name: "ask", match: { user: "(?i)^ask me" }, reply: [{ text: "One thing only you can decide." }, { tool: "ask_user", args: colour }] },
    { name: "open", match: { user: "(?i)^ask openly" }, reply: [{ tool: "ask_user", args: { question: "What should be true when this is done?" } }] },
    { name: "after-ask", match: { tool: "ask_user" }, reply: [{ text: "Told: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

/** /plan's turns: "plan <word>" writes .kyro/plans/<word>.md and asks for approval recommending `then`. */
function plans(...ps: [word: string, then: string][]): Script["turns"] {
  return ps.flatMap(([w, then]) => [
    {
      name: "plan-" + w,
      match: { user: `(?i)^\\[/plan\\] Plan this work: ${w}` },
      reply: [{ text: "I read the settings page." }, { tool: "write_file", args: { file_path: `.kyro/plans/${w}.md`, content: `# ${w}\n\n## Goal\nA dark mode toggle on the settings page.\n\n## Changes\n- web/theme.css (new)\n\n## Checks\n- \`git --version\`: git runs\n` } }],
    },
    { name: "approve-" + w, match: { tool: "write_file", tool_result: `plans/${w}[.]md` }, reply: [{ tool: "approve_plan", args: { plan_file: `.kyro/plans/${w}.md`, then } }] },
  ]);
}

const planning: Script = {
  models: [model],
  turns: [...plans(["keep", "keep"], ["now", "now"], ["flow", "workflow"], ["change", "keep"], ["esc", "keep"]), { name: "after-tool", match: { after: "tool" }, reply: [{ text: "Told: {{tool_result}}" }] }],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

const agree = (goal: string, check: string) => ({ tool: "workflow", args: { action: "agree", goal, criteria: [{ check, proves: "git runs" }] } });

const goals: Script = {
  models: [model],
  turns: [
    // the criteria, agreed or sent back and offered again
    { name: "agree", match: { user: "(?i)^\\[/goal\\] Goal: a hello file" }, reply: [{ text: "Here is how we will know." }, agree("A hello file exists", "git --version")] },
    { name: "agree-again", match: { tool: "workflow", tool_result: "wants the criteria changed" }, reply: [agree("A hello file exists", "git --version --build-options")] },
    { name: "agreed", match: { tool: "workflow", tool_result: "agreed the criteria" }, reply: [{ text: "Agreed. I start the work." }] },
    // Kyro's automatic turns: verify runs the criteria
    { name: "auto-hello", match: { user: "(?s)^\\[Kyro\\] The goal is not met.*Goal: A hello file exists" }, reply: [{ tool: "verify", args: { checks: ["git --version --build-options"] } }] },
    { name: "auto-other", match: { user: "(?s)^\\[Kyro\\] The goal is not met.*Goal: Another goal" }, reply: [{ tool: "verify", args: { checks: ["git --no-such-flag"] } }] },
    { name: "verified", match: { tool: "verify" }, reply: [{ text: "Every criterion passes." }] },
    // another goal, whose check fails: Kyro's turns make no progress
    { name: "agree-other", match: { user: "(?i)^(\\[/goal\\] Goal: another goal|yes, agree them)" }, reply: [agree("Another goal", "git --no-such-flag")] },
    { name: "after-tool", match: { after: "tool" }, reply: [{ text: "Told: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

async function shot(app: App, name: string): Promise<void> {
  if (process.env.KD_SHOTS) await app.page.screenshot({ path: join(process.env.KD_SHOTS, name + ".png") });
}

async function ends(app: App, id: string): Promise<number> {
  return (await app.transcript(id)).items.filter((i) => i.kind === "turn_end").length;
}

async function done(app: App, id: string, n: number): Promise<void> {
  await expect
    .poll(async () => {
      const t = await app.transcript(id);
      return t.items.filter((i) => i.kind === "turn_end").length > n && /^(ready|idle)$/.test(String(t.state.status?.state));
    }, { timeout: 45_000 })
    .toBe(true);
}

/** The docked question card, settled (its chosen row has the focus, or its field). */
async function asks(page: Page, caption: string, question: string | RegExp): Promise<Locator> {
  const c = page.locator('[data-kdp="question"]');
  await expect(c).toBeVisible({ timeout: 20_000 });
  await expect(c).toContainText(caption);
  await expect(c.getByRole("heading")).toContainText(question);
  await expect(c.locator('[role="radio"][aria-checked="true"], input').first()).toBeFocused({ timeout: 5000 });
  return c;
}

/** The animations running now (their names and where): none while a card waits. */
async function moving(page: Page): Promise<string[]> {
  return await page.evaluate(() =>
    document
      .getAnimations()
      .filter((a) => a.playState === "running" && a.effect?.getComputedTiming().endTime === Infinity)
      .map((a) => {
        const t = (a.effect as KeyframeEffect | null)?.target as Element | null;
        return `${(a as CSSAnimation).animationName ?? "animation"} on ${t?.tagName.toLowerCase()}.${t?.getAttribute("class") ?? ""}`;
      }),
  );
}

/** What the model was told for its newest call of a tool. */
async function told(app: App, tool: string): Promise<string> {
  return (await app.fake!.chats()).filter((c) => c.tool_name === tool).at(-1)?.tool_result ?? "";
}

async function slash(app: App, id: string, text: string): Promise<number> {
  const n = await ends(app, id);
  await app.sendMessage(text);
  return n;
}

test("ask_user: the Recommended answer, a number, its own answer, Esc, and a question with no options", async ({ launch }) => {
  const app = await launch({ script: questions });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  let n = await slash(app, id, "ask me");
  let c = await asks(page, "KYRO ASKS · COLOUR", "Which colour should the button be?");
  const rows = c.getByRole("radio");
  await expect(rows).toHaveCount(3);
  await expect(rows.nth(0)).toContainText("Red");
  await expect(rows.nth(0)).toContainText("Loud");
  await expect(rows.nth(1)).toContainText("Blue");
  await expect(rows.nth(1)).toContainText("Recommended");
  await expect(rows.nth(2)).toContainText("Something else");
  await expect(rows.nth(2)).toContainText("type your own answer");
  // the Recommended answer is chosen first
  await expect(rows.nth(1)).toHaveAttribute("aria-checked", "true");
  await expect(c).toContainText("↑↓ choose · 1–3 pick · Enter confirm · Esc skip");
  await app.waitForText("waiting for your answer");
  // Shift Tab does nothing while a question waits
  await page.keyboard.press("Shift+Tab");
  await page.waitForTimeout(400);
  expect((await app.transcript(id)).state.status?.mode).toBe("ask");
  await shot(app, "questions-01-ask-user");
  // nothing moves while it waits: the call that asks has no spinner row
  expect(await moving(page)).toEqual([]);
  await page.keyboard.press("Enter");
  await app.waitForText("You answered: Blue");
  await done(app, id, n);
  expect(await told(app, "ask_user")).toContain("Blue");

  // A number picks at once.
  n = await slash(app, id, "ask me again");
  c = await asks(page, "KYRO ASKS · COLOUR", "Which colour");
  await page.keyboard.press("1");
  await app.waitForText("You answered: Red");
  await done(app, id, n);
  expect(await told(app, "ask_user")).toContain("Red");

  // Its own answer: the last row opens a field; Enter sends the words.
  n = await slash(app, id, "ask me once more");
  c = await asks(page, "KYRO ASKS · COLOUR", "Which colour");
  await c.getByRole("radio").nth(2).click();
  const own = c.getByPlaceholder("type your own answer");
  await expect(own).toBeFocused();
  await own.fill("Teal, to match the logo");
  await shot(app, "questions-02-own-answer");
  await own.press("Enter");
  await app.waitForText("You answered: Teal, to match the logo");
  await done(app, id, n);
  expect(await told(app, "ask_user")).toContain("Teal, to match the logo");

  // Esc skips it: the model hears there was no answer.
  n = await slash(app, id, "ask me at last");
  c = await asks(page, "KYRO ASKS · COLOUR", "Which colour");
  await page.keyboard.press("Escape");
  await expect(c).toBeHidden();
  await done(app, id, n);
  expect((await app.transcript(id)).items.findLast((i) => i.kind === "question")?.fields.resolved?.dismissed).toBe(true);
  expect(await told(app, "ask_user")).not.toMatch(/Blue|Red|Teal/);
  await app.waitForText("Skipped");

  // No options: the field alone, focused.
  n = await slash(app, id, "ask openly");
  c = await asks(page, "KYRO ASKS", "What should be true when this is done?");
  await expect(c.getByRole("radio")).toHaveCount(0);
  const field = c.getByPlaceholder("Type your answer");
  await expect(field).toBeFocused();
  await expect(c).toContainText("Enter sends · Esc skips it");
  await shot(app, "questions-03-text-only");
  await field.fill("The page has a dark mode toggle");
  await field.press("Enter");
  await done(app, id, n);
  expect(await told(app, "ask_user")).toContain("The page has a dark mode toggle");
});

test("/plan: the PLAN document and its approval card, each answer and Esc", async ({ launch }) => {
  const app = await launch({ prefs: { theme: "dark" }, script: planning, git: true });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  // Ask mode: writing the plan asks first (the only file /plan writes).
  let n = await slash(app, id, "/plan keep: dark mode for the settings page");
  const perm = page.locator('[data-kdp="permission"]');
  await expect(perm).toBeVisible({ timeout: 20_000 });
  await expect(perm.getByRole("heading")).toContainText(".kyro/plans/keep.md");
  await expect(perm.locator('[role="radio"][aria-checked="true"]')).toBeFocused({ timeout: 5000 });
  await page.keyboard.press("2"); // don't ask again for edits: the next plans write unasked
  let c = await asks(page, "KYRO ASKS · PLAN", "Approve this plan");
  await expect(c.getByRole("heading").locator("code")).toHaveText(".kyro/plans/keep.md");
  const rows = c.getByRole("radio");
  await expect(rows).toHaveCount(4);
  await expect(rows.nth(0)).toContainText("Build it with a workflow");
  await expect(rows.nth(1)).toContainText("Build it now");
  await expect(rows.nth(2)).toContainText("Keep it for later");
  await expect(rows.nth(2)).toContainText("Recommended");
  await expect(rows.nth(3)).toContainText("Change it");
  await expect(rows.nth(2)).toHaveAttribute("aria-checked", "true");
  await expect(c).toContainText("Esc sends it back unanswered");
  // the plan itself, above the card, in the conversation
  const doc = page.getByRole("log", { name: "Conversation" });
  await expect(doc.getByText("PLAN", { exact: true }).last()).toBeVisible();
  await expect(doc.getByText("A dark mode toggle on the settings page.").last()).toBeVisible();
  await expect(page.getByRole("contentinfo")).toContainText("waiting for your answer");
  await shot(app, "plan-01-approval-card");
  // nothing moves while it waits: the call that asks has no spinner row
  expect(await moving(page)).toEqual([]);
  await page.keyboard.press("Enter");
  await app.waitForText("You answered: Keep it for later");
  await done(app, id, n);
  expect(await told(app, "approve_plan")).toMatch(/The user approved \.kyro\/plans\/keep\.md .*They chose: keep it for later/);
  await app.waitForText("approved · kept for later");
  expect(existsSync(join(app.home.project, ".kyro", "plans", "keep.md"))).toBe(true);

  // Build it now, asked with Options' Plan first: the next message plans.
  const box = page.locator("[data-testid=composer]");
  await box.getByRole("button", { name: /^Options for this session/ }).click();
  await page.getByRole("switch", { name: "Plan first" }).click();
  await expect(page.getByRole("switch", { name: "Plan first" })).toBeChecked();
  await page.keyboard.press("Escape");
  n = await slash(app, id, "now: a small fix");
  c = await asks(page, "KYRO ASKS · PLAN", "Approve this plan");
  await expect(c.getByRole("radio").nth(1)).toHaveAttribute("aria-checked", "true");
  await page.keyboard.press("2");
  await done(app, id, n);
  expect(await told(app, "approve_plan")).toContain("They chose: build it now, without a workflow");

  // Build it with a workflow.
  n = await slash(app, id, "/plan flow: a bigger change");
  c = await asks(page, "KYRO ASKS · PLAN", "Approve this plan");
  await c.getByRole("radio").nth(0).click();
  await done(app, id, n);
  expect(await told(app, "approve_plan")).toContain("They chose: build it with a workflow");

  // Change it: the words go back to the model; the plan is not approved.
  n = await slash(app, id, "/plan change: something to change");
  c = await asks(page, "KYRO ASKS · PLAN", "Approve this plan");
  await page.keyboard.press("4");
  const say = c.getByPlaceholder("say what to change");
  await expect(say).toBeFocused();
  await say.fill("Keep the toggle on the settings page, not the header.");
  await shot(app, "plan-02-change-it");
  await say.press("Enter");
  await done(app, id, n);
  expect(await told(app, "approve_plan")).toContain("The user did not approve the plan. Their answer: Keep the toggle on the settings page, not the header.");

  // Esc sends it back unanswered.
  n = await slash(app, id, "/plan esc: one more");
  c = await asks(page, "KYRO ASKS · PLAN", "Approve this plan");
  await page.keyboard.press("Escape");
  await done(app, id, n);
  expect(await told(app, "approve_plan")).toContain("closed the plan box without choosing");
});

test("/goal: criteria sent back and agreed, Kyro carries the goal on until it is met; paused, replaced, cleared", async ({ launch }) => {
  test.setTimeout(240_000);
  const app = await launch({ prefs: { theme: "dark" }, script: goals, git: true });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  // Options › Set a goal…: the message box takes the goal's words.
  await page.locator("[data-testid=composer]").getByRole("button", { name: /^Options for this session/ }).click();
  await page.getByRole("button", { name: "Set a goal…" }).click();
  const goalBox = page.getByRole("textbox", { name: "Message: the goal" });
  await expect(goalBox).toBeVisible();
  let n = await ends(app, id);
  await goalBox.fill("a hello file exists");
  await goalBox.press("Enter");
  let c = await asks(page, "KYRO ASKS · GOAL", "Are these the success criteria for this goal?");
  await expect(c.getByRole("radio")).toHaveCount(2);
  await expect(c.getByRole("radio").nth(0)).toContainText("Yes, these are right");
  await expect(c.getByRole("radio").nth(0)).toContainText("Recommended");
  await expect(c.getByRole("radio").nth(1)).toContainText("Change them");
  await expect(c).toContainText("Esc leaves them unagreed");
  const log = page.getByRole("log", { name: "Conversation" });
  await expect(log.getByText("git --version", { exact: true }).last()).toBeVisible();
  // the panel's GOAL section says it is being agreed; the status bar's chip
  await expect(page.getByRole("complementary").getByText(/agreeing/).first()).toBeVisible();
  await expect(page.getByRole("contentinfo")).toContainText("waiting for your answer");
  await shot(app, "goal-01-criteria-card");
  // nothing moves while it waits: the call that asks has no spinner row
  expect(await moving(page)).toEqual([]);

  // Change them: the model offers them again.
  await page.keyboard.press("2");
  const say = c.getByPlaceholder("say what to change");
  await say.fill("Also print the build options.");
  await say.press("Enter");
  c = await asks(page, "KYRO ASKS · GOAL", "Are these the success criteria");
  expect(await told(app, "workflow")).toContain("The user wants the criteria changed: Also print the build options.");
  await expect(log.getByText("git --version --build-options", { exact: true }).last()).toBeVisible();

  // Agreed: the goal is active, Kyro carries it on by itself, verify runs
  // the criteria, and the goal is met.
  await page.keyboard.press("1");
  await app.waitForText("You agreed: Yes, these are right");
  await expect.poll(async () => (await app.transcript(id)).state.desktop?.goal?.status, { timeout: 60_000 }).toMatch(/^(met|paused|blocked|not_met)$/);
  const ended = (await app.transcript(id)).state.desktop.goal;
  const verified = (await app.fake!.chats()).filter((r) => r.tool_name === "verify").map((r) => r.tool_result);
  expect(ended.status, `the goal ${ended.status}: ${ended.why}; verify said: ${verified.join(" | ")}`).toBe("met");
  await done(app, id, n);
  const goal = (await app.transcript(id)).state.desktop.goal;
  expect(goal.criteria[0].text).toBe("git --version --build-options");
  await app.waitForText("Kyro carries on with the goal");
  await expect(log.getByText(/Goal met/).first()).toBeVisible({ timeout: 15_000 });
  expect((await app.fake!.chats()).some((r) => r.tool_name === "verify")).toBe(true);
  await shot(app, "goal-02-met");

  // Another goal: its criteria left unagreed (Esc), then agreed in the next
  // message; its check fails, so Kyro's automatic turns make no progress
  // and the goal pauses by itself.
  n = await slash(app, id, "/goal another goal");
  c = await asks(page, "KYRO ASKS · GOAL", "Are these the success criteria");
  await page.keyboard.press("Escape");
  await done(app, id, n);
  expect(await told(app, "workflow")).toContain("did not answer");
  expect((await app.transcript(id)).state.desktop?.goal?.status).toBe("agreeing");
  n = await slash(app, id, "yes, agree them");
  c = await asks(page, "KYRO ASKS · GOAL", "Are these the success criteria");
  await page.keyboard.press("1");
  await expect.poll(async () => (await app.transcript(id)).state.desktop?.goal?.status, { timeout: 60_000 }).toBe("paused");
  await done(app, id, n);
  await app.waitForText("Goal paused");
  const panel = page.getByRole("complementary");
  await expect(panel.getByRole("button", { name: "Resume" })).toBeVisible();
  await shot(app, "goal-03-paused");

  // A new goal while one is set: asked first; keeping it changes nothing.
  await app.sendMessage("/goal a hello file exists");
  const replace = page.getByRole("dialog").filter({ hasText: "Replace the goal?" });
  await expect(replace).toBeVisible({ timeout: 15_000 });
  await expect(replace).toContainText("A goal is set already");
  await expect(replace).toContainText("Another goal");
  await expect(replace.getByRole("button", { name: "Keep the current goal" })).toBeFocused();
  await page.waitForTimeout(700);
  await shot(app, "goal-04-replace-dialog");
  await replace.getByRole("button", { name: "Keep the current goal" }).click();
  await expect(replace).toBeHidden();
  await page.waitForTimeout(1000);
  expect((await app.transcript(id)).state.desktop?.goal?.text).toBe("Another goal");
  expect((await app.transcript(id)).state.desktop?.goal?.status).toBe("paused");

  // Clear, from the panel.
  await panel.getByRole("button", { name: "Clear" }).click();
  await app.waitForText("Goal cleared");
  await expect.poll(async () => (await app.transcript(id)).state.desktop?.goal?.status ?? "none").not.toBe("paused");
});

const flowPlan = "# Flow\n\n## Goal\nA dark mode toggle.\n\n## Checks\n- `git --version`: git runs\n";
const workflows: Script = {
  models: [model],
  turns: [
    { name: "plan", match: { user: "(?i)^\\[/plan\\] Plan this work: flow" }, reply: [{ tool: "write_file", args: { file_path: ".kyro/plans/flow.md", content: flowPlan } }] },
    { name: "approve", match: { tool: "write_file", tool_result: "plans/flow[.]md" }, reply: [{ tool: "approve_plan", args: { plan_file: ".kyro/plans/flow.md", then: "workflow" } }] },
    { name: "start", match: { tool: "approve_plan", tool_result: "build it with a workflow" }, reply: [{ tool: "workflow", args: { action: "start", plan_file: ".kyro/plans/flow.md" } }] },
    { name: "checks", match: { tool: "workflow", tool_result: "Workflow started" }, reply: [{ text: "One check needs a change." }, { tool: "workflow", args: { action: "checks", checks: ["git --version", "git status --short"], reason: "the plan's check needs the tree's state too" } }] },
    { name: "stop", times: 1, match: { tool: "workflow", tool_result: "(?i)checks|kept" }, reply: [{ tool: "workflow", args: { action: "stop", reason: "the plan missed the mobile layout" } }] },
    { name: "after-tool", match: { after: "tool" }, reply: [{ text: "Told: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

test("a running workflow asks: a change of its checks (Now and Proposed), and stopping it", async ({ launch }) => {
  const app = await launch({ prefs: { theme: "dark" }, script: workflows, git: true, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await app.command(id, { type: "set_control", name: "mode", value: "auto" });

  const n = await slash(app, id, "/plan flow: a dark mode toggle");
  let c = await asks(page, "KYRO ASKS · PLAN", "Approve this plan");
  await expect(c.getByRole("radio").nth(0)).toHaveAttribute("aria-checked", "true");
  await page.keyboard.press("Enter");

  // The workflow started; it asks to change its checks, with both lists above.
  c = await asks(page, "KYRO ASKS · CHECKS", "Change the workflow's checks? Reason given: the plan's check needs the tree's state too");
  expect(await told(app, "workflow")).toContain("Workflow started at build from the approved plan .kyro/plans/flow.md");
  const log = page.getByRole("log", { name: "Conversation" });
  await expect(log.getByText("git status --short", { exact: true }).last()).toBeVisible();
  await expect(c.getByRole("radio").nth(0)).toContainText("Change them");
  await expect(c.getByRole("radio").nth(1)).toContainText("Keep them");
  await expect(c).toContainText("Esc keeps them");
  expect(await moving(page)).toEqual([]);
  // the panel's WORKFLOW: its Build phase waits for the answer (not a permission)
  await expect(page.getByRole("complementary")).toContainText("waiting for your answer");
  await shot(app, "workflow-01-checks-card");
  await page.keyboard.press("1");

  // Then it asks to stop: Keep going, with why, first.
  c = await asks(page, "KYRO ASKS · WORKFLOW", /Stop the workflow in the Build phase\? Reason given: the plan missed the mobile layout/);
  await expect(c.getByRole("radio").nth(0)).toContainText("Stop it");
  await expect(c.getByRole("radio").nth(1)).toContainText("Keep going");
  await shot(app, "workflow-02-stop-card");
  await page.keyboard.press("2");
  const why = c.getByPlaceholder("say why");
  await expect(why).toBeFocused();
  await why.fill("Finish the build first.");
  await why.press("Enter");
  await done(app, id, n);
  expect(await told(app, "workflow")).toContain("Finish the build first.");
  // the workflow still runs, with the changed checks
  const wf = (await app.transcript(id)).items.findLast((i) => i.kind === "workflow");
  expect(wf?.fields.state).toBe("running");
});
