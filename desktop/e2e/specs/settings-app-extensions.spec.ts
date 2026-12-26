// Settings › Extensions, in the real window: an MCP server added from the
// form (a small stdio server written for the test), its tools listed,
// turned off and on, checked and removed; skills, hooks, your agents and
// your commands as the session loaded them; a plugin added from a folder,
// turned off and on, updated to a newer version and removed; code
// intelligence listed. Each change is checked in the engine's files.

import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { test, expect, type App } from "../lib/fixtures.ts";
import { until } from "../lib/env.ts";
import { openSettings, readJSON, section, shot, stub, stubCalls, waitSettings } from "./settings-lib.ts";

/** A minimal MCP server over stdio (newline-delimited JSON-RPC): one tool, echo. */
const mcpServer = `
import { createInterface } from "node:readline";
const rl = createInterface({ input: process.stdin });
const send = (m) => process.stdout.write(JSON.stringify(m) + "\\n");
rl.on("line", (line) => {
  let m;
  try { m = JSON.parse(line); } catch { return; }
  if (m.method === "initialize") send({ jsonrpc: "2.0", id: m.id, result: { protocolVersion: m.params?.protocolVersion ?? "2025-06-18", capabilities: { tools: {} }, serverInfo: { name: "kd-echo", version: "1.0.0" } } });
  else if (m.method === "tools/list") send({ jsonrpc: "2.0", id: m.id, result: { tools: [{ name: "echo", description: "Says the text back.", inputSchema: { type: "object", properties: { text: { type: "string" } }, required: ["text"] }, annotations: { readOnlyHint: true } }] } });
  else if (m.method === "tools/call") send({ jsonrpc: "2.0", id: m.id, result: { content: [{ type: "text", text: "echo: " + (m.params?.arguments?.text ?? "") }] } });
  else if (m.method === "ping") send({ jsonrpc: "2.0", id: m.id, result: {} });
  else if (m.id !== undefined) send({ jsonrpc: "2.0", id: m.id, error: { code: -32601, message: "no method " + m.method } });
});
`;

/** Says yes to the engine setup's question (installing a plugin, adding a server), when it asks one. */
async function yesIfAsked(page: Page): Promise<string> {
  const d = page.locator("[data-testid=settings] dialog.kds-dialog[open]").last();
  try {
    await d.waitFor({ state: "visible", timeout: 6000 });
  } catch {
    return "";
  }
  const title = ((await d.locator("h2").first().textContent()) ?? "").trim();
  await d.locator(".dlg-buttons .btn.primary").first().click();
  return title;
}

function ext(app: App) {
  return section(app.page, "extensions");
}

test("MCP servers: one added from the form, its tools, off and on, checked, removed", async ({ launch }) => {
  const app = await launch();
  const page = app.page;
  const script = join(app.home.root, "kd-echo.mjs");
  writeFileSync(script, mcpServer);
  const sec = await openSettings(app, "extensions", "Extensions");
  await expect(sec.getByText("No MCP servers yet")).toBeVisible({ timeout: 20_000 });

  // The form: a command (stdio), its arguments.
  await sec.getByRole("button", { name: "Add an MCP server" }).click();
  const form = sec.getByRole("form", { name: "Add an MCP server" });
  await form.getByRole("radiogroup", { name: "How Kyro reaches it" }).getByRole("radio", { name: "Command (stdio)" }).click();
  await form.getByLabel("Name", { exact: true }).fill("kd-echo");
  await form.getByLabel("Command").fill(process.execPath);
  await form.getByLabel("Arguments").fill(`"${script}"`);
  await shot(app, "extensions-mcp-form");
  await form.getByRole("button", { name: "Add the server" }).click();
  const asked = await yesIfAsked(page);
  const s = await waitSettings(app, (s) => !!s.mcp_servers?.["kd-echo"], "the MCP server saved");
  expect(s.mcp_servers["kd-echo"].command.toLowerCase()).toBe(process.execPath.toLowerCase());
  expect(s.mcp_servers["kd-echo"].args).toEqual([script]);
  // Loaded into this session: connected, with its tool.
  const item = sec.locator(".item").filter({ hasText: "kd-echo" });
  await expect(item).toContainText("1 tool", { timeout: 30_000 });
  await sec.getByRole("button", { name: "More for kd-echo" }).click();
  await page.getByRole("menuitem", { name: /Show its tools/ }).click();
  await expect(item.locator("code", { hasText: "echo" })).toBeVisible();
  await shot(app, "extensions-mcp-connected");
  test.info().annotations.push({ type: "asked", description: asked || "(no question)" });

  // Off, then on again (the /mcp picker's own actions).
  await sec.getByRole("button", { name: "More for kd-echo" }).click();
  await page.getByRole("menuitem", { name: "Turn off" }).click();
  await expect(item).toContainText("off", { timeout: 20_000 });
  await waitSettings(app, (s) => s.mcp_servers?.["kd-echo"]?.enabled === false);
  await item.getByRole("button", { name: "Turn on" }).click();
  await expect(item).toContainText("1 tool", { timeout: 30_000 });
  await waitSettings(app, (s) => s.mcp_servers?.["kd-echo"]?.enabled !== false);

  // Check all servers: it answers with its tool.
  await sec.getByRole("button", { name: "Check all servers" }).click();
  const checks = sec.getByRole("region", { name: "Server checks" });
  await expect(checks).toContainText(/kd-echo\s*answers · 1 tools/, { timeout: 30_000 });
  await shot(app, "extensions-mcp-checked");

  // The model is offered the tool on the next turn.
  await page.keyboard.press("Escape");
  await app.sendMessage("what tools");
  await app.waitForText("Fake reply to: what tools", 30_000).catch(() => app.waitForText("OK."));
  const req = (await app.fake!.chats()).at(-1)!;
  expect((req.tools ?? []).join(" ")).toMatch(/kd-echo.*echo|echo/);

  // Remove: asked inline, then gone from the settings and the list.
  const again = await openSettings(app, "extensions");
  await again.getByRole("button", { name: "More for kd-echo" }).click();
  await page.getByRole("menuitem", { name: /Remove/ }).click();
  await again.getByRole("group", { name: "Remove kd-echo?" }).getByRole("button", { name: "Remove it" }).click();
  await waitSettings(app, (s) => !s.mcp_servers?.["kd-echo"], "the MCP server removed");
  await expect(again.locator(".item").filter({ hasText: "kd-echo" })).toHaveCount(0, { timeout: 20_000 });
});

test("skills, hooks, your agents, your commands and code intelligence as the session loaded them", async ({ launch }) => {
  const app = await launch({
    settings: { hooks: { pre_tool: [{ match: "edit|write_file", command: "echo before-edit" }], stop: [{ command: "echo turn-ended" }] } },
  });
  // Files the session reads at its start: written now, picked up by Reload extensions.
  const home = app.home.dir;
  mkdirSync(join(home, "skills", "kd-skill"), { recursive: true });
  writeFileSync(join(home, "skills", "kd-skill", "SKILL.md"), "---\nname: kd-skill\ndescription: Checks the E2E skills list.\n---\nDo the check.\n");
  mkdirSync(join(home, "agents"), { recursive: true });
  writeFileSync(join(home, "agents", "kd-reviewer.md"), "---\nname: kd-reviewer\ndescription: Reviews a change for the E2E test.\ntools: read_file, grep_search\n---\nReview it.\n");
  mkdirSync(join(home, "commands"), { recursive: true });
  writeFileSync(join(home, "commands", "kd-hello.md"), "---\ndescription: Says hello for the E2E test.\n---\nSay hello.\n");
  const page = app.page;
  const sec = await openSettings(app, "extensions");
  await page.getByRole("button", { name: "Reload extensions" }).click();
  await expect(sec.locator(".item").filter({ hasText: "kd-skill" })).toContainText("Checks the E2E skills list", { timeout: 30_000 });
  await expect(sec.locator(".hook").filter({ hasText: "Before a tool" })).toContainText("echo before-edit");
  await expect(sec.locator(".hook").filter({ hasText: "Before a tool" })).toContainText("edit|write_file");
  await expect(sec.locator(".hook").filter({ hasText: "The turn ended" })).toContainText("echo turn-ended");
  const agent = sec.locator(".item").filter({ hasText: "kd-reviewer" });
  await expect(agent).toContainText("Reviews a change for the E2E test");
  await expect(agent).toContainText("reads only");
  await expect(sec.locator(".item").filter({ hasText: "/kd-hello" })).toContainText("Says hello for the E2E test");
  await expect(sec.locator("ul.lsp li").first()).toBeVisible();
  await shot(app, "extensions-loaded");

  // An agent opens in the editor (the backend's OpenPath, stubbed here).
  await stub(app, { OpenPath: null });
  await sec.getByRole("button", { name: "Open kd-reviewer in your editor" }).click();
  const call = await until("the agent opened", async () => (await stubCalls(app, "OpenPath")).at(-1));
  expect(String(call.args[0].path).toLowerCase()).toBe(join(home, "agents", "kd-reviewer.md").toLowerCase());
  expect(call.args[0].how).toBe("editor");

  // The command is in the / menu.
  await page.keyboard.press("Escape");
  await app.composer().fill("/kd-he");
  await expect(page.getByText("/kd-hello").first()).toBeVisible();
});

test("plugins: added from a folder, turned off and on, updated, removed", async ({ launch }) => {
  const app = await launch();
  const page = app.page;
  const src = join(app.home.root, "kd-plugin-src");
  mkdirSync(join(src, "commands"), { recursive: true });
  writeFileSync(join(src, "plugin.json"), JSON.stringify({ name: "kd-tools", version: "1.0.0", description: "Tools for the E2E test." }, null, 2));
  writeFileSync(join(src, "commands", "kd-one.md"), "---\ndescription: The first command.\n---\nOne.\n");
  const sec = await openSettings(app, "extensions");
  await expect(sec.getByText("No plugins yet")).toBeVisible({ timeout: 20_000 });

  // Add from a folder (the folder picker answered with the source).
  await sec.getByRole("button", { name: "Add a plugin" }).click();
  const form = sec.getByRole("form", { name: "Add a plugin" });
  await stub(app, { PickFolder: src });
  await form.getByRole("button", { name: "Choose a folder…" }).click();
  await expect(form.getByLabel("Git address or folder")).toHaveValue(src);
  await form.getByRole("button", { name: "Review and install" }).click();
  const asked = await yesIfAsked(page);
  expect(asked).toMatch(/kd-tools|install/i);
  const installed = join(app.home.dir, "plugins", "kd-tools", "plugin.json");
  await until("the plugin installed", () => existsSync(installed));
  const item = sec.locator(".item").filter({ has: page.locator(".item-name", { hasText: "kd-tools" }) });
  await expect(item).toContainText("v1.0.0", { timeout: 30_000 });
  await expect(item).toContainText("Tools for the E2E test.");
  await shot(app, "extensions-plugin-installed");

  // Off and on.
  const sw = sec.getByRole("switch", { name: /^kd-tools/ });
  await expect(sw).toHaveAttribute("aria-checked", "true");
  await sw.click();
  await waitSettings(app, (s) => (s.plugins_disabled ?? []).includes("kd-tools"));
  await expect(sw).toHaveAttribute("aria-checked", "false", { timeout: 20_000 });
  await sw.click();
  await waitSettings(app, (s) => !(s.plugins_disabled ?? []).includes("kd-tools"));
  await expect(sw).toHaveAttribute("aria-checked", "true", { timeout: 20_000 });

  // A newer version at the source: Update reviews it and installs it.
  writeFileSync(join(src, "plugin.json"), JSON.stringify({ name: "kd-tools", version: "1.1.0", description: "Tools for the E2E test, newer." }, null, 2));
  writeFileSync(join(src, "commands", "kd-two.md"), "---\ndescription: The second command.\n---\nTwo.\n");
  await item.getByRole("button", { name: "Update" }).click();
  await yesIfAsked(page);
  await until("the plugin updated", () => readJSON(installed)?.version === "1.1.0");
  expect(existsSync(join(app.home.dir, "plugins", "kd-tools", "commands", "kd-two.md"))).toBe(true);
  await expect(item).toContainText("v1.1.0", { timeout: 30_000 });
  await shot(app, "extensions-plugin-updated");

  // Remove.
  await item.getByRole("button", { name: "Remove kd-tools" }).click();
  await sec.getByRole("group", { name: "Remove kd-tools?" }).getByRole("button", { name: "Remove it" }).click();
  await until("the plugin removed", () => !existsSync(installed));
  await expect(item).toHaveCount(0, { timeout: 20_000 });
  expect(readFileSync(join(src, "plugin.json"), "utf8")).toContain("1.1.0"); // the source is left as it was
});
