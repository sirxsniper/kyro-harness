// Background jobs in the real window: a server the model starts on the
// session's port ($KYRO_PORT), a job printing as it runs and one that ends
// by itself. The work view and the right panel show each job's output, the
// address it serves (opened in the browser through the backend), copy its
// output and log path, and stop a job (the two-step Stop, S from the keys,
// the panel's Stop, Stop all); each stop ends the job's process for real.

import { test, expect, type App } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { catchCalls, forgetCaught, idle, rightTab, shot, waitCaught } from "./work-lib.ts";

const files = {
  // A tiny server on the session's port, as Kyro tells servers to use.
  "serve.js":
    "const port = Number(process.env.KYRO_PORT || process.argv[2]);\n" +
    "require('http').createServer((q, r) => r.end('hello from job')).listen(port, '127.0.0.1', () => console.log('serving on http://localhost:' + port));\n",
  // Prints a line every 200 ms until stopped.
  "tick.js": "let n = 0;\nconsole.log('ticker started');\nsetInterval(() => console.log('tick ' + ++n), 200);\n",
  "quick.js": "console.log('quick job done');\n",
};

const script: Script = {
  models: [{ id: "fake-model", context: 131072, loaded: true }],
  turns: [
    { name: "server", match: { user: "(?i)start the server" }, reply: [{ text: "Starting it." }, { tool: "run_shell_command", args: { command: "node serve.js", is_background: true } }] },
    { name: "ticker", match: { user: "(?i)start the ticker" }, reply: [{ tool: "run_shell_command", args: { command: "node tick.js", is_background: true } }] },
    { name: "quick", match: { user: "(?i)run a quick job" }, reply: [{ tool: "run_shell_command", args: { command: "node quick.js", is_background: true } }] },
    { name: "after-start", match: { tool: "run_shell_command" }, reply: [{ text: "Started: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

/** A job item of the session, by its id (job1 …). */
async function job(app: App, id: string, jobId: string) {
  return (await app.transcript(id)).items.find((it) => it.kind === "job" && it.id === jobId);
}

/** Whether the server answers at the port. */
async function answers(port: number): Promise<boolean> {
  try {
    const r = await fetch(`http://127.0.0.1:${port}/`, { signal: AbortSignal.timeout(1500) });
    return (await r.text()) === "hello from job";
  } catch {
    return false;
  }
}

test("jobs: output, the port it serves, copy, and stop from the work view, the panel and Stop all", async ({ launch }) => {
  const app = await launch({ script, files, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  await catchCalls(app, ["OpenExternal", "OpenPath", "ClipboardWrite"]);

  // The server: a job item running, serving on the session's port.
  await app.sendMessage("start the server");
  await app.waitForText("Started background job");
  await idle(app, id);
  const server = await app.waitForItem(id, (it) => it.kind === "job" && (it.fields.tail ?? []).some((l: string) => l.includes("serving on")), "the server's first line");
  const port = Number(/localhost:(\d+)/.exec(server.fields.tail.join("\n"))![1]);
  expect(port).toBeGreaterThan(1024);
  expect(await answers(port)).toBe(true);
  expect(server.fields.command).toBe("node serve.js");
  expect(server.fields.pid).toBeGreaterThan(0);
  const serverId = server.id;

  // The ticker and the quick one.
  await app.sendMessage("start the ticker");
  await app.waitForText(/Started background job \d+ \(running\)[\s\S]*tick/);
  await idle(app, id);
  await app.sendMessage("run a quick job");
  await idle(app, id);
  const ticker = (await app.transcript(id)).items.find((it) => it.kind === "job" && it.fields.command === "node tick.js")!;
  const quick = await app.waitForItem(id, (it) => it.kind === "job" && it.fields.command === "node quick.js" && !!it.fields.ended_at, "the quick job's end");
  expect(quick.fields.exit_code ?? 0).toBe(0);

  // The right panel: RUNNING with both running jobs, the server's address, and the quick one just ended.
  const panel = await rightTab(app, "Work");
  await expect(panel.getByRole("heading", { name: "Running" })).toBeVisible();
  await expect(panel.locator(".card").filter({ hasText: "node serve.js" })).toBeVisible();
  await expect(panel.locator(".card").filter({ hasText: "node tick.js" })).toBeVisible();
  await expect(panel.getByRole("button", { name: `localhost:${port}` })).toBeVisible();
  await shot(app, "work-jobs-01-panel-running");
  await panel.getByRole("button", { name: `localhost:${port}` }).click();
  expect(await waitCaught(app, "OpenExternal")).toBe(`http://localhost:${port}`);

  // The work view: the list of jobs, the server's detail with its output, address, pid and log.
  await page.keyboard.press("Control+e");
  const view = page.getByRole("region", { name: "Work" });
  // the running two under JOBS, the quick one under JUST ENDED (the AgentsJobs board)
  await expect(view.getByRole("listbox", { name: "Jobs" }).getByRole("option")).toHaveCount(2);
  await expect(view.getByRole("listbox", { name: "Just ended" }).getByRole("option")).toHaveCount(1);
  await expect(view.getByRole("listbox", { name: "Just ended" }).getByRole("option")).toContainText(/exit 0 · ended/);
  await expect(view.locator(".summary")).toContainText("2 running");
  await expect(view.locator(".summary")).toContainText("1 finished");

  // Open in its own window (spec 8a): a second window on this session's work
  // view, with no such button again; closing it leaves the first.
  await view.getByRole("button", { name: "Open in its own window" }).click();
  let own = undefined as typeof page | undefined;
  await expect
    .poll(() => (own = app.browser.contexts().flatMap((c) => c.pages()).find((p) => p !== page && /view=work/.test(p.url()))) !== undefined, { timeout: 20_000 })
    .toBe(true);
  await own!.waitForLoadState("domcontentloaded");
  const ownView = own!.getByRole("region", { name: "Work" });
  await expect(ownView).toBeVisible({ timeout: 20_000 });
  await expect(ownView.getByRole("listbox", { name: "Jobs" }).getByRole("option")).toHaveCount(2);
  await expect(ownView.getByRole("button", { name: "Open in its own window" })).toHaveCount(0);
  await own!.getByRole("button", { name: "Close", exact: true }).click();
  await expect.poll(() => own!.isClosed() || !app.browser.contexts().flatMap((c) => c.pages()).includes(own!), { timeout: 15_000 }).toBe(true);
  expect(app.proc.exitCode).toBeNull();
  await view.getByRole("option", { name: new RegExp(`${serverId.replace("job", "job ")}\\b.*node serve\\.js`) }).click();
  const detail = view.getByRole("main", { name: "Detail" });
  await expect(detail.getByRole("heading", { level: 2 })).toContainText("running");
  await expect(detail).toContainText(`pid ${server.fields.pid}`);
  await expect(detail.locator(".out")).toContainText(`serving on http://localhost:${port}`);
  await expect(detail.locator(".out")).not.toContainText("earlier lines");
  await expect(view.getByRole("option", { name: /node serve\.js/ })).toContainText(`serving localhost:${port}`);
  await expect(detail.getByRole("button", { name: `serving localhost:${port}` })).toBeVisible();
  await shot(app, "work-jobs-02-server-detail");
  await forgetCaught(app);
  await detail.getByRole("button", { name: `serving localhost:${port}` }).click();
  expect(await waitCaught(app, "OpenExternal")).toBe(`http://localhost:${port}`);
  // Copy the output, copy the log's path, open the log.
  await detail.getByRole("button", { name: "Copy the output" }).click();
  expect(await waitCaught(app, "ClipboardWrite")).toContain(`serving on http://localhost:${port}`);
  await app.waitForText("Copied the output");
  await forgetCaught(app);
  await detail.getByRole("button", { name: "Copy", exact: true }).click();
  expect(await waitCaught(app, "ClipboardWrite")).toBe(server.fields.log);
  await detail.getByRole("button", { name: "Open", exact: true }).click();
  const opened = await waitCaught(app, "OpenPath");
  expect(opened.path).toBe(server.fields.log);
  expect(opened.how).toBe("editor");

  // The ticker's output moves while it runs.
  await view.getByRole("option", { name: /node tick\.js/ }).click();
  await expect(detail.locator(".out")).toContainText(/tick \d+/);
  const first = await detail.locator(".out").innerText();
  await expect.poll(async () => await detail.locator(".out").innerText(), { timeout: 10_000 }).not.toBe(first);
  // The log, not the item's last five lines (spec 8a: its last 5,000 lines):
  // from its first line, so no "earlier lines" note.
  await expect(detail.locator(".out .ol").first()).toHaveText("ticker started");
  await expect.poll(async () => await detail.locator(".out .ol").count(), { timeout: 10_000 }).toBeGreaterThan(8);
  await expect(detail.locator(".out")).not.toContainText("the earlier lines are in the file above");
  await shot(app, "work-jobs-03-ticker-output");

  // The quick one ended by itself: exit 0, no Stop.
  await view.getByRole("option", { name: /node quick\.js/ }).click();
  await expect(detail.getByRole("heading", { level: 2 })).toContainText("exit 0");
  await expect(detail.locator(".out")).toContainText("quick job done");
  await expect(detail.getByRole("button", { name: /^Stop/ })).toHaveCount(0);

  // Stop the server from the keys: S asks, Keep it running keeps it, S then Stop it stops it.
  await view.getByRole("option", { name: /node serve\.js/ }).click();
  await page.keyboard.press("s");
  const ask = view.getByRole("group", { name: new RegExp(`Stop ${serverId.replace("job", "job ")}\\?`) });
  await expect(ask).toBeVisible();
  await shot(app, "work-jobs-04-stop-confirm");
  await ask.getByRole("button", { name: "Keep it running" }).click();
  await expect(ask).toBeHidden();
  expect(await answers(port)).toBe(true);
  await page.keyboard.press("s");
  await ask.getByRole("button", { name: "Stop it" }).click();
  await expect.poll(async () => String((await job(app, id, serverId))?.fields.state), { timeout: 15_000 }).toMatch(/stop/i);
  await expect.poll(() => answers(port), { timeout: 10_000 }).toBe(false);
  await expect(detail.getByRole("heading", { level: 2 })).toContainText("stopped");
  expect((await job(app, id, serverId))?.fields.stopped_by).toBe("the user");

  // Stop the ticker from the right panel's Running card.
  await page.keyboard.press("Escape");
  await expect(view).toBeHidden();
  const tickerName = ticker.id.replace("job", "job ");
  await panel.getByRole("button", { name: `Stop ${tickerName}` }).click();
  await panel.getByRole("group", { name: `Stop ${tickerName}?` }).getByRole("button", { name: "Stop it" }).click();
  await expect.poll(async () => String((await job(app, id, ticker.id))?.fields.state), { timeout: 15_000 }).toMatch(/stop/i);
  const lines = (await job(app, id, ticker.id))!.fields.tail.join("\n");
  await page.waitForTimeout(1000);
  expect((await job(app, id, ticker.id))!.fields.tail.join("\n")).toBe(lines);
  await expect(panel.getByRole("heading", { name: "Running" })).toBeHidden();

  // Stop all: two more jobs, both stopped by the head's Stop all.
  await app.sendMessage("start the server again");
  await idle(app, id);
  await app.sendMessage("start the ticker again");
  await idle(app, id);
  await page.keyboard.press("Control+e");
  await expect(view.getByRole("button", { name: "Stop all" })).toBeVisible();
  await view.getByRole("button", { name: "Stop all" }).click();
  const all = view.getByRole("group", { name: "Stop every background job and agent?" });
  await expect(all).toBeVisible();
  await shot(app, "work-jobs-05-stop-all");
  await all.getByRole("button", { name: "Stop all" }).click();
  await expect
    .poll(async () => (await app.transcript(id)).items.filter((it) => it.kind === "job" && /running/i.test(String(it.fields.state))).length, { timeout: 15_000 })
    .toBe(0);
  await expect.poll(() => answers(port), { timeout: 10_000 }).toBe(false);
  await expect(view.getByRole("button", { name: "Stop all" })).toBeHidden();
  await shot(app, "work-jobs-06-all-stopped");
});
