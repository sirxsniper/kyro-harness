// Subagents in the real window: one the model runs inside the turn (its
// steps under its row, its report, Copy the report) and one in the
// background, watched live (its task, its steps, what it does now, in the
// work view and the right panel) and stopped with the two-step Stop: the
// agent ends as stopped, its model request is dropped and the command it
// was running ends.

import { statSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { catchCalls, idle, rightTab, shot, waitCaught } from "./work-lib.ts";

const files = {
  "README.md": "# Demo\n",
  "notes.txt": "one\ntwo\n",
  // Beats a file every 200 ms until stopped.
  "beat.js": "const fs = require('fs');\nconsole.log('beating');\nsetInterval(() => fs.writeFileSync('beat.txt', String(Date.now())), 200);\n",
};

const explorer = "You are an explorer";

const script: Script = {
  models: [{ id: "fake-model", context: 131072, loaded: true }],
  turns: [
    // The main agent.
    { name: "quick", match: { user: "(?i)use a quick helper" }, reply: [{ tool: "agent", args: { role: "explorer", task: "List the files quickly and report.", title: "List the files" } }] },
    { name: "slow", match: { user: "(?i)use a background helper" }, reply: [{ tool: "agent", args: { role: "explorer", task: "Watch the beat slowly and report.", title: "Watch the beat", background: true } }] },
    { name: "after-agent", match: { tool: "agent" }, reply: [{ text: "The helper: {{tool_result}}" }] },
    // A helper is told its role and task in its first message (the
    // system prompt is Kyro's own).
    // The quick helper: one read, then its report.
    { name: "quick-1", match: { user: "List the files quickly", after: "user" }, reply: [{ text: "Reading." }, { tool: "read_file", args: { file_path: "README.md" } }] },
    { name: "quick-2", match: { tool: "read_file", any: "List the files quickly" }, reply: [{ text: "Report: README.md, notes.txt and beat.js." }] },
    // The slow helper: a search, then a command that runs until it is stopped.
    { name: "slow-1", match: { user: "Watch the beat slowly", after: "user" }, reply: [{ text: "Looking first." }, { tool: "glob", args: { pattern: "*.txt" } }] },
    { name: "slow-2", match: { tool: "glob", any: "Watch the beat slowly" }, reply: [{ tool: "run_shell_command", args: { command: "node beat.js", timeout: 300 } }] },
    { name: "slow-3", match: { tool: "run_shell_command", any: "Watch the beat slowly" }, reply: [{ text: "Report: it beat." }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

/** The agent items of the session. */
async function agents(app: App, id: string) {
  return (await app.transcript(id)).items.filter((it) => it.kind === "agent");
}

test("agents: one inside the turn with its steps and report, one in the background watched live and stopped", async ({ launch }) => {
  const app = await launch({ script, files, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await catchCalls(app, ["ClipboardWrite"]);

  // Inside the turn: the agent row with its steps, the report back to the model.
  await app.sendMessage("use a quick helper");
  await app.waitForText("The helper: ");
  await idle(app, id);
  const quick = (await agents(app, id)).find((a) => a.fields.task === "List the files quickly and report.")!;
  expect(quick.fields.title).toMatch(/^agent \d+$/);
  expect(quick.fields.background).toBe(false);
  expect(quick.fields.state).toBe("finished");
  expect(String(quick.fields.report)).toContain("Report: README.md, notes.txt and beat.js.");
  const quickSteps = (await app.transcript(id)).items.filter((it) => it.parent === quick.id && it.kind === "tool_call");
  expect(quickSteps.map((s) => s.fields.name)).toEqual(["read_file"]);
  const asked = (await app.fake!.chats()).filter((c) => c.turn === "quick-1" || c.turn === "quick-2");
  expect(asked.length).toBe(2);
  expect(asked[0].user).toContain(explorer);

  // The work view: the agent, its task, what it did and its report; C copies the report.
  await page.keyboard.press("Control+e");
  const view = page.getByRole("region", { name: "Work" });
  const quickRow = view.getByRole("option", { name: new RegExp(`${quick.fields.title} · explorer`) });
  await quickRow.click();
  await expect(quickRow).not.toContainText("bg");
  const detail = view.getByRole("main", { name: "Detail" });
  await expect(detail.getByRole("heading", { level: 2 })).toContainText(quick.fields.title);
  await expect(detail).toContainText("inside the turn");
  await expect(detail).toContainText("List the files quickly and report.");
  await expect(detail.locator(".steps")).toContainText("README.md");
  await expect(detail.locator(".report")).toContainText("Report: README.md, notes.txt and beat.js.");
  await expect(detail.getByRole("button", { name: /^Stop/ })).toHaveCount(0);
  await shot(app, "work-agents-01-finished-agent");
  await page.keyboard.press("c");
  expect(await waitCaught(app, "ClipboardWrite")).toContain("Report: README.md, notes.txt and beat.js.");
  await app.waitForText("Copied the report");
  await page.keyboard.press("Escape");

  // In the background: it starts, the turn ends, and it works on.
  await app.sendMessage("use a background helper");
  await app.waitForText(/The helper: .*agent \d+/i);
  await idle(app, id);
  const slow = await app.waitForItem(id, (it) => it.kind === "agent" && it.fields.task === "Watch the beat slowly and report." && /node beat\.js/.test(String(it.fields.activity ?? "")), "the helper running its command");
  const name = String(slow.fields.title);
  expect(slow.fields.background).toBe(true);
  expect(slow.fields.state).toBe("running");
  const beat = join(app.home.project, "beat.txt");
  await expect.poll(() => statSync(beat, { throwIfNoEntry: false })?.mtimeMs ?? 0, { timeout: 10_000 }).toBeGreaterThan(0);

  // Watched from the right panel: its card says what it does now.
  const panel = await rightTab(app, "Work");
  const card = panel.locator(".card").filter({ hasText: name });
  await expect(card).toBeVisible();
  await expect(card).toContainText("explorer");
  await expect(card.locator(".activity")).toContainText("Shell node beat.js");
  await shot(app, "work-agents-03-panel-running");
  await card.getByRole("button", { name: "Open" }).click();

  // Watched in the work view: running first, its steps so far, what it does now.
  await expect(view).toBeVisible();
  const row = view.getByRole("option", { name: new RegExp(`${name} · explorer`) });
  await expect(row).toHaveAttribute("aria-selected", "true");
  await expect(row).toContainText("bg");
  await expect(row).toContainText("Shell node beat.js");
  await expect(view).not.toContainText("run_shell_command");
  await expect(view.getByRole("listbox", { name: "Agents" }).getByRole("option").first()).toContainText(name);
  await expect(detail).toContainText("in the background");
  await expect(detail).toContainText("Watch the beat slowly and report.");
  await expect(detail.locator(".steps")).toContainText("*.txt");
  await expect(detail.locator(".now")).toContainText("Shell node beat.js");
  await expect(detail.locator(".report")).toHaveCount(0);
  await expect(detail).toContainText("Not reported yet.");
  await expect(view.locator(".summary")).toContainText("1 running");
  await shot(app, "work-agents-04-watching");

  // Stop: S asks, Stop it stops it.
  await page.keyboard.press("s");
  const ask = view.getByRole("group", { name: `Stop ${name} (explorer)?` });
  await expect(ask).toBeVisible();
  await shot(app, "work-agents-05-stop-confirm");
  await ask.getByRole("button", { name: "Stop it" }).click();
  await expect.poll(async () => (await agents(app, id)).find((a) => a.id === slow.id)?.fields.state, { timeout: 15_000 }).toBe("stopped");
  const stopped = (await agents(app, id)).find((a) => a.id === slow.id)!;
  expect(stopped.fields.stopped_by).toBe("the user");
  await expect(detail.locator(".report")).toContainText("Stopped by the user before finishing");
  // Its steps say each thing once: what it ran on, the result, the time.
  await expect(detail.locator(".steps .step").first()).toHaveText(/^\s*Find\s*\*\.txt\s*·\s*1 file\s*(?:[\d.]+m?s)?\s*$/);
  await expect(detail.locator(".steps .step").nth(1)).toHaveText(/^\s*Shell\s*node beat\.js\s*·\s*stopped\s*(?:[\d.]+m?s)?\s*$/);
  await expect(detail).toContainText("stopped by the user");
  await expect(detail.getByRole("button", { name: /^Stop/ })).toHaveCount(0);
  // Its command ended with it: the beat stops.
  await page.waitForTimeout(1000);
  const last = statSync(beat).mtimeMs;
  await page.waitForTimeout(1500);
  expect(statSync(beat).mtimeMs).toBe(last);
  // It asked the model nothing more.
  expect((await app.fake!.chats()).filter((c) => c.turn === "slow-3")).toHaveLength(0);
  await shot(app, "work-agents-06-stopped");
});
