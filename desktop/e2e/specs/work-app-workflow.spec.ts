// A workflow in the real window, all five phases with their subagents: the
// model writes a plan, the user approves it on its card ("Build it with a
// workflow"), and the workflow builds it (a builder), critiques it (a
// critic), reviews it (a reviewer, whose confirmed list the fix applies),
// fixes it (a builder) and runs the final checks. The right panel's
// WORKFLOW section and the work view follow it while it runs and when it
// is done; the core's workflow and the project's files say the same. A
// second run is stopped from the work view while its reviewer works.

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script, Step } from "../lib/fake.ts";
import { pick, rightTab, shot, turnsEnded } from "./work-lib.ts";

const plan = "# Greeting\n\n## Goal\nWrite greet.txt with a greeting.\n\n## Steps\n1. Write greet.txt.\n\n## Checks\n- `node check.js`: greet.txt greets\n";

const files = {
  "check.js": "const t = require('fs').readFileSync('greet.txt', 'utf8');\nif (!/hello/i.test(t)) { console.error('no greeting'); process.exit(1); }\nconsole.log('greets: ' + t.trim());\n",
};

// A helper's first message carries its role and its task (the system
// prompt is Kyro's own); the main agent's requests never hold a role's
// words, so the helpers' turns come first.
const builder = "(?s)You are a builder with a fresh.*";

/** The workflow's script; review: what the reviewer does before its report (a pause, or hanging until stopped). */
function script(review: Step[]): Script {
  return {
    models: [{ id: "fake-model", context: 131072, loaded: true }],
    turns: [
      // The helpers.
      { name: "build-1", match: { user: "Build step: write greet", after: "user" }, reply: [{ tool: "write_file", args: { file_path: "greet.txt", content: "hello world\n" } }] },
      { name: "build-2", match: { tool: "write_file", any: builder + "Build step" }, reply: [{ tool: "verify", args: {} }] },
      { name: "build-3", match: { tool: "verify", any: builder + "Build step" }, reply: [{ text: "Report: wrote greet.txt; verify passed." }] },
      { name: "critic-1", match: { user: "Critique: compare greet", after: "user" }, reply: [{ tool: "read_file", args: { file_path: "greet.txt" } }] },
      { name: "critic-2", match: { tool: "read_file", any: "(?s)You are a critic.*Critique: compare" }, reply: [{ text: "Proposals:\n1. Capitalise the greeting: Hello world." }] },
      { name: "review-1", match: { user: "Review: judge the proposal", after: "user" }, reply: [{ text: "Reading the file." }, { tool: "read_file", args: { file_path: "greet.txt" } }] },
      {
        name: "review-2",
        match: { tool: "read_file", any: "(?s)You are a reviewer.*Review: judge" },
        reply: [...review, { text: "Verdict: Ready after fixes.\n\n## Confirmed\n1. Capitalise the greeting in greet.txt: proposal 1 holds, the file reads hello world." }],
      },
      { name: "fix-1", match: { user: "Fix step: capitalise", after: "user" }, reply: [{ tool: "edit", args: { file_path: "greet.txt", old_string: "hello", new_string: "Hello" } }] },
      { name: "fix-2", match: { tool: "edit", any: builder + "Fix step" }, reply: [{ tool: "verify", args: {} }] },
      { name: "fix-3", match: { tool: "verify", any: builder + "Fix step" }, reply: [{ text: "Report: capitalised greet.txt; verify passed." }] },
      // The main agent: the plan, its approval, the start, then each phase as Kyro wakes it.
      { name: "plan", match: { user: "(?i)build the greeting" }, reply: [{ text: "Planning it." }, { tool: "write_file", args: { file_path: ".kyro/plans/greet.md", content: plan } }] },
      { name: "approve", match: { tool: "write_file", tool_result: "greet[.]md" }, reply: [{ tool: "approve_plan", args: { plan_file: ".kyro/plans/greet.md", then: "workflow" } }] },
      { name: "start", match: { tool: "approve_plan" }, reply: [{ tool: "workflow", args: { action: "start", plan_file: ".kyro/plans/greet.md" } }] },
      { name: "to-builder", match: { tool: "workflow", tool_result: "Workflow started at build" }, reply: [{ tool: "agent", args: { role: "builder", task: "Build step: write greet.txt with hello world.", title: "Build the greeting" } }] },
      { name: "started", match: { tool: "agent", tool_result: "Started [a-z]+ as agent" }, reply: [{ text: "It works on it in the background." }] },
      { name: "to-critique", match: { user: "The builder of the build step has ended" }, reply: [{ tool: "workflow", args: { action: "advance", phase: "critique", result: "greet.txt written; its check passes." } }] },
      { name: "to-critic", match: { tool: "workflow", tool_result: "Now in critique" }, reply: [{ tool: "agent", args: { role: "critic", task: "Critique: compare greet.txt with the plan.", title: "Critique the greeting" } }] },
      { name: "to-review", match: { user: "The workflow is in the critique step" }, reply: [{ tool: "workflow", args: { action: "advance", phase: "review", result: "One proposal: capitalise the greeting." } }] },
      { name: "to-reviewer", match: { tool: "workflow", tool_result: "Now in review" }, reply: [{ tool: "agent", args: { role: "reviewer", task: "Review: judge the proposal to capitalise greet.txt.", title: "Review the greeting" } }] },
      { name: "to-fix", match: { user: "The workflow is in the review step" }, reply: [{ tool: "workflow", args: { action: "advance", phase: "fix", result: "Confirmed: capitalise the greeting." } }] },
      { name: "to-fixer", match: { tool: "workflow", tool_result: "Now in fix" }, reply: [{ tool: "agent", args: { role: "builder", task: "Fix step: capitalise greet.txt.", title: "Fix the greeting" } }] },
      { name: "to-final", match: { user: "The builder of the fix step has ended" }, reply: [{ tool: "workflow", args: { action: "advance", phase: "final_checks", result: "Capitalised the greeting." } }] },
      { name: "final", match: { tool: "workflow", tool_result: "Now in final_checks" }, reply: [{ tool: "verify", args: {} }] },
      { name: "to-done", match: { tool: "verify", tool_result: "PASS" }, reply: [{ tool: "workflow", args: { action: "advance", phase: "done", result: "The final checks passed." } }] },
      { name: "done", match: { tool: "workflow", tool_result: "Now in done" }, reply: [{ text: "The workflow is done: greet.txt says Hello world." }] },
    ],
    default: { reply: [{ text: "Noted: {{user}}" }] },
  };
}

/** The session's workflow item. */
async function workflow(app: App, id: string) {
  return (await app.transcript(id)).items.findLast((it) => it.kind === "workflow");
}

/** "build:done critique:running …" */
const phases = (wf: any) => (wf?.fields.phases ?? []).map((p: any) => `${p.name}:${p.state}`).join(" ");

/** Sends the message and approves the plan on its card with "Build it with a workflow". */
async function startWorkflow(app: App, id: string) {
  await app.sendMessage("build the greeting");
  await app.waitForText("Build it with a workflow");
  const card = await app.waitForItem(id, (it) => it.kind === "question" && it.fields.header === "Plan", "the plan's card");
  expect(card.fields.options.map((o: any) => o.label)).toEqual(["Build it with a workflow", "Build it now", "Keep it for later"]);
  expect(card.fields.options[0].recommended).toBe(true);
  await shot(app, "work-workflow-01-approve-plan");
  await pick(app.page, 1);
}

test("workflow: all five phases with their agents, followed in the right panel and the work view", async ({ launch }) => {
  const app = await launch({ script: script([{ wait_ms: 4000 }]), files, git: true, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await startWorkflow(app, id);

  // While the reviewer works: build and critique done, review running with its agent.
  await expect.poll(async () => phases(await workflow(app, id)), { timeout: 30_000 }).toBe("build:done critique:done review:running fix:todo final_checks:todo");
  const panel = await rightTab(app, "Work");
  const section = panel.getByRole("region", { name: "Workflow" }).or(panel.locator("section.wf")).first();
  await expect(section.getByRole("heading", { name: "Workflow" })).toBeVisible();
  await expect(section.getByRole("button", { name: "Greeting" })).toBeVisible();
  const steps = section.locator("ol.phases > li");
  await expect(steps).toHaveCount(5);
  await expect(steps.locator(".pname")).toHaveText(["Build", "Critique", "Review", "Fix", "Final checks"]);
  await expect(steps.nth(2).locator(".pname")).toHaveClass(/now/);
  await expect(steps.nth(2)).toContainText("reviewer");
  await expect(steps.nth(3)).toContainText("waits");
  await shot(app, "work-workflow-02-review-running-panel");

  // The work view at the same moment: the workflow row (Review · 3 of 5), its steps, the reviewer at work.
  await page.keyboard.press("Control+e");
  const view = page.getByRole("region", { name: "Work" });
  const row = view.getByRole("listbox", { name: "Workflow" }).getByRole("option");
  await expect(row).toContainText("Review · 3 of 5");
  await row.click();
  const detail = view.getByRole("main", { name: "Detail" });
  await expect(detail.getByRole("heading", { level: 2 })).toHaveText("Greeting");
  await expect(detail.locator(".plan")).toContainText(".kyro/plans/greet.md");
  await expect(detail.locator(".plan")).toContainText("Phase 3 of 5 · Review");
  await expect(detail.getByRole("button", { name: /Stop the workflow/ })).toBeVisible();
  const review = detail.locator("li.step").nth(2);
  await expect(review.getByRole("button").first()).toHaveAttribute("aria-expanded", "true");
  await expect(review.getByRole("table", { name: "Agents of Review" })).toContainText("reviewer");
  await expect(review.locator(".main")).toContainText("waiting on the reviewer");
  await expect(view.getByRole("listbox", { name: "Agents" }).getByRole("option")).toHaveCount(3);
  await shot(app, "work-workflow-03-review-running-view");

  // To the end: fix and final checks, then done; the file as the fix left it.
  await expect.poll(async () => (await workflow(app, id))?.fields.state, { timeout: 45_000 }).toBe("finished");
  await expect.poll(async () => String((await app.transcript(id)).state.status?.state), { timeout: 30_000 }).toMatch(/^(ready|idle)$/);
  const wf = (await workflow(app, id))!;
  expect(phases(wf)).toBe("build:done critique:done review:done fix:done final_checks:done");
  expect(wf.fields.plan_file).toBe(".kyro/plans/greet.md");
  expect(wf.fields.checks).toEqual(["node check.js"]);
  expect(wf.fields.phases.map((p: any) => p.result ?? "")).toEqual([
    "greet.txt written; its check passes.",
    "One proposal: capitalise the greeting.",
    "Confirmed: capitalise the greeting.",
    "Capitalised the greeting.",
    "The final checks passed.",
  ]);
  expect(readFileSync(join(app.home.project, "greet.txt"), "utf8")).toBe("Hello world\n");
  // Each phase had its own helper, as the model asked.
  const agents = (await app.transcript(id)).items.filter((it) => it.kind === "agent");
  expect(agents.map((a) => `${a.fields.phase}:${a.fields.role}:${a.fields.state}`)).toEqual(["build:builder:finished", "critique:critic:finished", "review:reviewer:finished", "fix:builder:finished"]);
  const asked = (await app.fake!.chats()).map((c) => c.turn);
  for (const t of ["build-1", "build-3", "critic-1", "critic-2", "review-1", "review-2", "fix-1", "fix-3", "to-done", "done"]) expect(asked).toContain(t);
  expect((await app.transcript(id)).items.findLast((it) => it.kind === "assistant_message")?.fields.text).toBe("The workflow is done: greet.txt says Hello world.");

  // The work view when done: Finished, every step done, each step's agents; Enter folds them all.
  await expect(detail.locator(".state")).toHaveText("Finished");
  await expect(detail.getByRole("button", { name: /Stop the workflow/ })).toHaveCount(0);
  await expect(detail.locator("li.step .n")).toHaveText(["Build", "Critique", "Review", "Fix", "Final checks"]);
  await expect(detail.locator("li.step .count")).toHaveText(["1/1", "1/1", "1/1", "1/1"]);
  await expect(detail.locator(".checks")).toHaveText("node check.js");
  await expect(view.getByRole("listbox", { name: "Agents" }).getByRole("option")).toHaveCount(4);
  await row.focus();
  await page.keyboard.press("Enter");
  await expect(detail.locator("li.step .srow[aria-expanded=true]")).toHaveCount(5);
  await expect(detail.getByRole("table", { name: "Agents of Critique" })).toContainText("critic");
  await expect(detail.getByRole("table", { name: "Agents of Fix" })).toContainText("builder");
  await shot(app, "work-workflow-04-finished-view");
  await page.keyboard.press("Enter");
  await expect(detail.locator("li.step .srow[aria-expanded=true]")).toHaveCount(0);
  // A step's agent opens its own detail.
  await page.keyboard.press("Enter");
  await detail.getByRole("table", { name: "Agents of Review" }).getByRole("button").first().click();
  await expect(detail.getByRole("heading", { level: 2 })).toContainText("agent");
  await expect(detail).toContainText("started in the Review phase");
  await expect(detail.locator(".report")).toContainText("## Confirmed");
  await page.keyboard.press("Escape");

  // The right panel when done.
  await expect(section.locator(".wf-end")).toHaveText("Finished");
  await expect(steps.locator(".pname.now")).toHaveCount(0);
  await shot(app, "work-workflow-05-finished-panel");
});

test("workflow: stopped from the work view while its reviewer works", async ({ launch }) => {
  const app = await launch({ script: script([{ hang: true }]), files, git: true, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await startWorkflow(app, id);
  await expect.poll(async () => phases(await workflow(app, id)), { timeout: 30_000 }).toBe("build:done critique:done review:running fix:todo final_checks:todo");
  const reviewer = await app.waitForItem(id, (it) => it.kind === "agent" && it.fields.role === "reviewer" && it.fields.state === "running", "the reviewer at work");
  const ended = await turnsEnded(app, id);

  await page.keyboard.press("Control+e");
  const view = page.getByRole("region", { name: "Work" });
  await view.getByRole("listbox", { name: "Workflow" }).getByRole("option").click();
  const detail = view.getByRole("main", { name: "Detail" });
  await detail.getByRole("button", { name: /Stop the workflow/ }).click();
  const ask = detail.getByRole("group", { name: "Stop the workflow? Its agents and jobs stop too." });
  await expect(ask).toBeVisible();
  await shot(app, "work-workflow-06-stop-confirm");
  await ask.getByRole("button", { name: "Stop it" }).click();

  // The workflow stops in review; its reviewer stops with it; nothing more is built.
  await expect.poll(async () => (await workflow(app, id))?.fields.state, { timeout: 20_000 }).toBe("stopped");
  const wf = (await workflow(app, id))!;
  expect(wf.fields.stopped_in).toBe("review");
  expect(phases(wf)).toBe("build:done critique:done review:stopped fix:todo final_checks:todo");
  await expect.poll(async () => (await app.transcript(id)).items.find((it) => it.id === reviewer.id)?.fields.state, { timeout: 15_000 }).toBe("stopped");
  expect(readFileSync(join(app.home.project, "greet.txt"), "utf8")).toBe("hello world\n");
  await expect(detail.locator(".state")).toHaveText("Stopped in Review");
  await expect(detail.getByRole("button", { name: /Stop the workflow/ })).toHaveCount(0);
  expect(await turnsEnded(app, id)).toBeGreaterThanOrEqual(ended);
  await shot(app, "work-workflow-07-stopped");
});
