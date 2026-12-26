// The task list in the real window: the model writes it with todo_write,
// the conversation's Tasks block, the right panel's TASKS section and the
// work view's Task list follow it as it changes, and the core keeps the
// same list.

import { test, expect } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { idle, rightTab, shot } from "./work-lib.ts";

const script: Script = {
  models: [{ id: "fake-model", context: 131072, reasoning: true, loaded: true }],
  turns: [
    {
      name: "list",
      match: { user: "(?i)^make a list" },
      reply: [
        { text: "Here is the plan." },
        {
          tool: "todo_write",
          args: {
            todos: [
              { content: "Read the code", status: "completed" },
              { content: "Write the change", status: "in_progress" },
              { content: "Run the tests", status: "pending" },
            ],
          },
        },
      ],
    },
    {
      name: "tick",
      match: { user: "(?i)^finish the list" },
      reply: [
        {
          tool: "todo_write",
          args: {
            todos: [
              { content: "Read the code", status: "completed" },
              { content: "Write the change", status: "completed" },
              { content: "Run the tests", status: "in_progress" },
            ],
          },
        },
      ],
    },
    { name: "after-list", match: { tool: "todo_write" }, reply: [{ text: "The list says: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

test("task list: written by the model, shown in the conversation, the right panel and the work view, and updated", async ({ launch }) => {
  const app = await launch({ script, settings: { mode: "auto" } });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  await app.sendMessage("make a list of the work");
  await app.waitForText("Task list saved (1 of 3 done)");
  await idle(app, id);

  // The core keeps the list as the model wrote it.
  const todo = await app.waitForItem(id, (it) => it.kind === "todo", "the todo item");
  expect(todo.fields.items.map((t: any) => `${t.status}:${t.text}`)).toEqual(["completed:Read the code", "in_progress:Write the change", "pending:Run the tests"]);

  // The conversation's Tasks block: 1 of 3, the task at work, and the list when opened.
  const block = page.locator("[data-kind=todo]").last();
  await expect(block.getByRole("button")).toContainText("1 of 3 · Write the change");
  if ((await block.getByRole("button").getAttribute("aria-expanded")) !== "true") await block.getByRole("button").click();
  await expect(block.locator("li")).toHaveText([/Read the code/, /Write the change/, /Run the tests/]);
  await expect(block.locator("li.completed")).toHaveText(/Read the code/);
  await expect(block.locator("li.in_progress")).toHaveText(/Write the change/);

  // The right panel's Work tab: TASKS 1 of 3 with its bar.
  const panel = await rightTab(app, "Work");
  await expect(panel.getByRole("heading", { name: "Tasks" })).toBeVisible();
  await expect(panel.getByRole("progressbar", { name: "Tasks done" })).toHaveAttribute("aria-valuenow", "1");
  await expect(panel.locator("ol.todos li")).toHaveCount(3);
  await shot(app, "work-tasks-01-conversation-and-panel");

  // The work view: the Task list row (1/3) and its detail.
  await page.keyboard.press("Control+e");
  const view = page.getByRole("region", { name: "Work" });
  const row = view.getByRole("option", { name: /Task list/ });
  await expect(row).toBeVisible();
  await expect(row).toContainText("1/3");
  await expect(row.getByRole("img", { name: "1 of 3 done" })).toBeVisible();
  await expect(view.getByRole("main", { name: "Detail" })).toContainText("1 of 3 tasks done");
  await expect(view.getByRole("main", { name: "Detail" }).locator("li")).toHaveText([/Read the code/, /Write the change/, /Run the tests/]);
  await shot(app, "work-tasks-02-work-view");

  // Back with Esc; the model ticks one more: every place follows.
  await page.keyboard.press("Escape");
  await expect(view).toBeHidden();
  await app.sendMessage("finish the list");
  await app.waitForText("Task list saved (2 of 3 done)");
  await idle(app, id);
  await expect
    .poll(async () => ((await app.transcript(id)).items.findLast((it) => it.kind === "todo")?.fields.items ?? []).map((t: any) => t.status).join(","))
    .toBe("completed,completed,in_progress");
  await expect(panel.getByRole("progressbar", { name: "Tasks done" })).toHaveAttribute("aria-valuenow", "2");
  await expect(page.locator("[data-kind=todo]").last().getByRole("button").first()).toContainText("2 of 3 · Run the tests");
  await page.keyboard.press("Control+e");
  await expect(view.getByRole("option", { name: /Task list/ })).toContainText("2/3");
  await expect(view.getByRole("main", { name: "Detail" })).toContainText("2 of 3 tasks done");
  await shot(app, "work-tasks-03-updated");
  await page.keyboard.press("Escape");
  await expect(app.composer()).toBeVisible();
});
