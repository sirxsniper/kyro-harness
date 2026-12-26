// The bench in the real window: /bench opens its picker of ready-made
// tests (grouped) and "Type your own prompt", which puts /bench in the
// message box; a run goes on beside the conversation, which stays free,
// in a folder of its own (Auto, no one to answer), then a judge scores it
// and the result card comes into the conversation. A second run is
// stopped with /jobs stop bench.

import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { catchCalls, idle, rightTab, shot, waitCaught } from "./work-lib.ts";

const verdict = JSON.stringify({
  checklist: [{ requirement: "hello.txt says hi", result: "met", evidence: "hello.txt holds hi" }],
  works: { starts: true, script_errors: false, tests_fail: false, phone_broken: false, problems: [] },
  run: "cat hello.txt",
});

const script: Script = {
  models: [{ id: "fake-model", context: 131072, loaded: true }],
  turns: [
    // The judge first: its first message carries its role.
    { name: "judge", match: { user: "You are a judge with a fresh" }, reply: [{ text: "Judged.\n```json\n" + verdict + "\n```" }] },
    // The bench's own run of the prompt, in its folder.
    { name: "bench-1", match: { user: "^write hello\\.txt saying hi$" }, reply: [{ wait_ms: 6000 },{ tool: "write_file", args: { file_path: "hello.txt", content: "hi\n" } }] },
    { name: "bench-2", match: { tool: "write_file", any: "write hello\\.txt saying hi" }, reply: [{ tool: "run_shell_command", args: { command: "cat hello.txt" } }] },
    { name: "bench-3", match: { tool: "run_shell_command", any: "write hello\\.txt saying hi" }, reply: [{ text: "hello.txt says hi." }] },
    // Runs that hang until they are stopped.
    { name: "slow", match: { user: "^count to a million$" }, reply: [{ hang: true }] },
    { name: "slower", match: { user: "^count to a billion$" }, reply: [{ hang: true }] },
    // The conversation, free meanwhile.
    { name: "chat", match: { user: "(?i)^are you free" }, reply: [{ text: "Yes: the bench runs beside us." }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

/** The bench's runs on disk (the home's bench/runs). */
function runs(app: App): string[] {
  const dir = join(app.home.dir, "bench", "runs");
  return existsSync(dir) ? readdirSync(dir).map((d) => join(dir, d)) : [];
}

test("bench: the picker, your own prompt, a run beside the conversation, the judged result card, and a stop", async ({ launch }) => {
  const app = await launch({ script, git: true, settings: { mode: "auto", bench_open_browser: false } });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  // /bench: the picker, its tests by category and your own prompt.
  await app.sendMessage("/bench");
  await app.waitForText("Bench: pick a test, or type your own prompt");
  const card = await app.waitForItem(id, (it) => it.kind === "picker" && !it.fields.resolved, "the bench's picker");
  const labels = card.fields.options.map((o: any) => o.label);
  expect(labels).toContain("Landing page");
  expect(labels).toContain("Sudoku");
  expect(labels[labels.length - 1]).toBe("Type your own prompt");
  expect(new Set(card.fields.options.map((o: any) => o.group)).size).toBeGreaterThan(3);
  await shot(app, "work-bench-01-picker");
  // The card's list: grouped tests, a filter; your own prompt at its end.
  const picker = page.locator("[data-kdp=picker]");
  await expect(picker.getByRole("listbox")).toBeVisible();
  await expect(picker.getByRole("option", { name: /Landing page/ })).toBeVisible();
  await expect(picker.getByRole("option")).toHaveCount(labels.length);
  await page.waitForTimeout(700);
  await picker.getByRole("option", { name: /Type your own prompt/ }).click();
  await expect(app.composer()).toHaveValue("/bench ");

  // Your own prompt: the run starts in a folder of its own; the conversation stays free.
  await app.composer().focus();
  await page.keyboard.type("write hello.txt saying hi");
  await page.keyboard.press("Enter");
  await app.waitForText("Bench: write hello.txt saying hi, in a fresh folder");
  await expect.poll(() => runs(app).length, { timeout: 15_000 }).toBe(1);
  await app.sendMessage("are you free?");
  await app.waitForText("Yes: the bench runs beside us.");
  await app.waitForText("The work view (Ctrl E) shows it");
  // The right panel's Work tab lists it under RUNNING, and the header's Work counts it.
  const panel = await rightTab(app, "Work");
  await expect(panel.getByRole("heading", { name: "Running" })).toBeVisible();
  await expect(panel.locator(".card").filter({ hasText: "write hello.txt saying hi" })).toBeVisible();
  await expect(panel).not.toContainText("Nothing is running");
  await shot(app, "work-bench-02-running");

  // While it runs: the status bar's bench chip opens the work view on it.
  await page.locator("footer").getByRole("button", { name: "bench" }).click();
  const view = page.getByRole("region", { name: "Work" });
  const row = view.getByRole("listbox", { name: "Bench" }).getByRole("option");
  await expect(row).toHaveAttribute("aria-selected", "true");
  await expect(row).toContainText("write hello.txt saying hi");
  const detail = view.getByRole("main", { name: "Detail" });
  await expect(detail.getByRole("heading", { level: 2 })).toContainText("running");
  await expect(detail.locator(".task").first()).toHaveText("write hello.txt saying hi");
  await expect(detail.locator(".folder")).toHaveText(runs(app)[0]);
  await expect(detail.getByRole("button", { name: /^Stop/ })).toBeVisible();
  await expect(view.locator(".summary")).toContainText("1 running");
  await shot(app, "work-bench-03-work-view-running");

  // The result card: finished, judged, with the run's folder; the folder holds what it made.
  const result = await app.waitForItem(id, (it) => it.kind === "command_output" && /BENCH/.test(String(it.fields.text)), "the bench's result card", 60_000);
  const text = String(result.fields.text);
  expect(text).toContain("write hello.txt saying hi");
  expect(text).toContain("Finished");
  expect(text).toMatch(/Score\s+\d/);
  expect(text).not.toContain("not judged");
  await app.waitForText(/BENCH\s+write hello\.txt saying hi/);
  const folder = runs(app)[0];
  const made = readdirSync(folder, { recursive: true }).map(String);
  const hello = made.find((f) => f.endsWith("hello.txt"));
  expect(hello).toBeTruthy();
  expect(readFileSync(join(folder, hello!), "utf8")).toBe("hi\n");
  // The judge was asked, once, with the request.
  const judged = (await app.fake!.chats()).filter((c) => c.turn === "judge");
  expect(judged).toHaveLength(1);
  expect(judged[0].user).toContain("write hello.txt saying hi");
  // The project itself was not touched.
  expect(existsSync(join(app.home.project, "hello.txt"))).toBe(false);
  // The work view after it: how it ended, its score; C copies its folder.
  await expect(detail.getByRole("heading", { level: 2 })).toContainText("score 100");
  // Spec 8a: WHAT IT HAS DONE (its steps) and WHAT IT CAME TO (Score, Files, Checks, Last run).
  await expect(detail.locator("section").filter({ hasText: "What it has done" })).toContainText("hello.txt");
  const came = detail.locator("section").filter({ hasText: "What it came to" });
  await expect(came).toContainText(/Score\s*100/);
  await expect(came).toContainText(/Files\s*1 made: hello\.txt/);
  await expect(came).toContainText("Last run");
  await expect(detail.getByRole("button", { name: /^Stop/ })).toHaveCount(0);
  await expect(page.locator("footer").getByRole("button", { name: "bench" })).toHaveCount(0);
  await catchCalls(app, ["ClipboardWrite"]);
  await row.focus();
  await page.keyboard.press("c");
  expect(await waitCaught(app, "ClipboardWrite")).toBe(folder);
  await shot(app, "work-bench-04-work-view-ended");
  await page.keyboard.press("Escape");
  await expect(view).toBeHidden();
  // The result card as spec 7 draws it: the test and how it ended, the rows,
  // the folder in full with Copy; the last run is rated with /bench rate.
  const benchCard = page.locator("[data-kind=bench_result]").last();
  await expect(benchCard).toContainText("✓ Finished");
  await expect(benchCard.locator("dt")).toContainText(["Score", "Time", "Model", "Folder", "Last run"]);
  await expect(benchCard.locator(".folder .path")).toHaveText(/hello-txt-saying-hi$/);
  await expect(page.locator("[data-kind=command_output] pre").filter({ hasText: "BENCH" })).toHaveCount(0);
  await shot(app, "work-bench-05-result-card");
  await benchCard.getByRole("radio", { name: "7" }).click();
  await benchCard.getByRole("textbox", { name: "A note on your score" }).fill("clean and quick");
  await benchCard.getByRole("button", { name: "Rate", exact: true }).click();
  await app.waitForText(/Rated write hello\.txt saying hi: /);
  await expect(benchCard).toContainText("Rated 7 of 10: clean and quick");

  // A run stopped from the work view: S asks, Stop it stops it.
  await app.sendMessage("/bench count to a billion");
  await expect.poll(async () => (await app.fake!.chats()).some((c) => c.turn === "slower"), { timeout: 15_000 }).toBe(true);
  await page.keyboard.press("Control+e");
  await view.getByRole("listbox", { name: "Bench" }).getByRole("option").click();
  await expect(detail.getByRole("heading", { level: 2 })).toContainText("count to a billion");
  await page.keyboard.press("s");
  const ask = detail.getByRole("group", { name: "Stop the bench (count to a billion)?" });
  await expect(ask).toBeVisible();
  await shot(app, "work-bench-06-stop-confirm");
  await ask.getByRole("button", { name: "Stop it" }).click();
  await expect(detail.getByRole("heading", { level: 2 })).toContainText("stopped", { timeout: 20_000 });
  await app.waitForItem(id, (it) => it.kind === "command_output" && /BENCH\s+count to a billion/.test(String(it.fields.text)), "the stopped bench's card", 30_000);
  await page.keyboard.press("Escape");

  // A run stopped with /jobs stop bench: it ends as stopped, its request to the model let go.
  await idle(app, id);
  await app.sendMessage("/bench count to a million");
  await app.waitForText("Bench: count to a million");
  await expect.poll(async () => (await app.fake!.chats()).some((c) => c.turn === "slow"), { timeout: 15_000 }).toBe(true);
  await app.sendMessage("/jobs stop bench");
  await app.waitForText(/the bench \(count to a million\)/i);
  const stopped = await app.waitForItem(id, (it) => it.kind === "command_output" && /BENCH\s+count to a million/.test(String(it.fields.text)), "the stopped bench's card", 30_000);
  expect(String(stopped.fields.text)).toMatch(/stopped/i);
  await expect.poll(async () => (await app.fake!.chats()).find((c) => c.turn === "slow")?.outcome, { timeout: 15_000 }).toMatch(/hung|gone|dropped/);
  await shot(app, "work-bench-07-stopped");
});
