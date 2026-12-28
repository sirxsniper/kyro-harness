// Settings › Extensions, in the real window: an MCP server added from the
// form (a small stdio server written for the test), its tools listed,
// turned off and on, checked and removed; hooks, your agents and your
// commands as the session loaded them, and a skill in its own section (the
// Skills card's row); a plugin added from a folder,
// turned off and on, updated to a newer version and removed; code
// intelligence listed. Each change is checked in the engine's files.

import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { createServer, type IncomingMessage, type ServerResponse } from "node:http";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { test, expect, type App } from "../lib/fixtures.ts";
import { until } from "../lib/env.ts";
import { keysFile, openSettings, readJSON, section, shot, stub, stubCalls, waitSettings } from "./settings-lib.ts";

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
  // one tool, said in the singular
  await expect(checks).toContainText(/kd-echo\s*answers · 1 tool\b/, { timeout: 30_000 });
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
  await expect(sec.locator(".hook").filter({ hasText: "Before a tool" })).toContainText("echo before-edit", { timeout: 30_000 });
  await expect(sec.locator(".hook").filter({ hasText: "Before a tool" })).toContainText("edit|write_file");
  await expect(sec.locator(".hook").filter({ hasText: "The turn ended" })).toContainText("echo turn-ended");
  const agent = sec.locator(".item").filter({ hasText: "kd-reviewer" });
  await expect(agent).toContainText("Reviews a change for the E2E test");
  await expect(agent).toContainText("reads only");
  await expect(sec.locator(".item").filter({ hasText: "/kd-hello" })).toContainText("Says hello for the E2E test");
  await expect(sec.locator("ul.lsp li").first()).toBeVisible();
  await shot(app, "extensions-loaded");

  // Skills have their own section: the card's row shows it, with the skill (the core's own list) and its switch
  await sec.getByRole("link", { name: /Skills have their own section/ }).click();
  const skills = page.locator("section#set-skills");
  await expect(skills.getByRole("heading", { level: 2 })).toBeInViewport();
  await expect(skills.getByRole("switch", { name: "kd-skill", exact: true })).toHaveAttribute("aria-checked", "true", { timeout: 30_000 });
  await expect(skills).toContainText("Checks the E2E skills list");
  await openSettings(app, "extensions");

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

/**
 * An MCP server at an address that asks for a sign-in (OAuth with PKCE, as
 * MCP's authorization says): 401 with its resource's metadata until a
 * token comes, the sign-in server's metadata, registration, an authorize
 * page that sends the browser straight back with a code, the token, then
 * MCP over HTTP with one tool.
 */
async function signInMCP(): Promise<{ url: string; origin: string; log: string[]; stop: () => Promise<void> }> {
  const log: string[] = [];
  let origin = "";
  const tokens = new Set<string>();
  const body = async (req: IncomingMessage) => {
    const parts: Buffer[] = [];
    for await (const b of req) parts.push(b as Buffer);
    return Buffer.concat(parts).toString("utf8");
  };
  const json = (res: ServerResponse, status: number, v: unknown, headers: Record<string, string> = {}) => {
    res.writeHead(status, { "content-type": "application/json", ...headers });
    res.end(JSON.stringify(v));
  };
  const server = createServer(async (req, res) => {
    const u = new URL(req.url ?? "/", origin);
    log.push(`${req.method} ${u.pathname}`);
    switch (u.pathname) {
      case "/.well-known/oauth-protected-resource":
      case "/.well-known/oauth-protected-resource/mcp":
        return json(res, 200, { resource: origin + "/mcp", authorization_servers: [origin], scopes_supported: ["tools"] });
      case "/.well-known/oauth-authorization-server":
        return json(res, 200, {
          issuer: origin,
          authorization_endpoint: origin + "/authorize",
          token_endpoint: origin + "/token",
          registration_endpoint: origin + "/register",
          response_types_supported: ["code"],
          grant_types_supported: ["authorization_code", "refresh_token"],
          code_challenge_methods_supported: ["S256"],
          token_endpoint_auth_methods_supported: ["none"],
          scopes_supported: ["tools"],
        });
      case "/register":
        await body(req);
        return json(res, 201, { client_id: "kd-client", token_endpoint_auth_method: "none" });
      case "/authorize": {
        const back = new URL(u.searchParams.get("redirect_uri") ?? "");
        back.searchParams.set("code", "kd-code");
        back.searchParams.set("state", u.searchParams.get("state") ?? "");
        res.writeHead(302, { location: back.toString() });
        return res.end();
      }
      case "/token": {
        const form = new URLSearchParams(await body(req));
        if (form.get("code") !== "kd-code" && form.get("grant_type") !== "refresh_token") return json(res, 400, { error: "invalid_grant" });
        const t = "mcp-at-" + Math.random().toString(36).slice(2);
        tokens.add(t);
        return json(res, 200, { access_token: t, token_type: "Bearer", expires_in: 3600, refresh_token: "mcp-rt-1" });
      }
      case "/mcp": {
        const auth = String(req.headers.authorization ?? "").replace(/^Bearer\s+/i, "");
        if (!tokens.has(auth)) {
          await body(req);
          res.writeHead(401, { "www-authenticate": `Bearer resource_metadata="${origin}/.well-known/oauth-protected-resource", scope="tools"`, "content-type": "application/json" });
          return res.end(JSON.stringify({ error: "invalid_token" }));
        }
        if (req.method !== "POST") {
          res.writeHead(405);
          return res.end();
        }
        const m = JSON.parse((await body(req)) || "{}");
        if (m.id === undefined) {
          res.writeHead(202);
          return res.end();
        }
        if (m.method === "initialize") return json(res, 200, { jsonrpc: "2.0", id: m.id, result: { protocolVersion: m.params?.protocolVersion ?? "2025-06-18", capabilities: { tools: {} }, serverInfo: { name: "kd-web", version: "1" } } });
        if (m.method === "tools/list") return json(res, 200, { jsonrpc: "2.0", id: m.id, result: { tools: [{ name: "lookup", description: "Looks a word up.", inputSchema: { type: "object", properties: { word: { type: "string" } } } }] } });
        return json(res, 200, { jsonrpc: "2.0", id: m.id, result: {} });
      }
    }
    json(res, 404, { error: "not_found" });
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", () => r()));
  const a = server.address();
  origin = `http://127.0.0.1:${typeof a === "object" && a ? a.port : 0}`;
  return { url: origin + "/mcp", origin, log, stop: () => new Promise<void>((r) => server.close(() => r())) };
}

test("MCP sign-in: a server at an address that needs one, signed in from Settings, its tool then loaded; signed out", async ({ launch }) => {
  const mcp = await signInMCP();
  try {
    // SSH_CONNECTION: the engine shows the page's address instead of opening the tester's browser.
    const app = await launch({ settings: { mcp_servers: { "kd-web": { url: mcp.url } } }, env: { SSH_CONNECTION: "127.0.0.1 1 127.0.0.1 2" } });
    const page = app.page;
    const id = (await app.sessions())[0].id;
    const sec = await openSettings(app, "extensions");
    const item = sec.locator(".item").filter({ has: page.locator(".item-name", { hasText: "kd-web" }) });
    await expect(item).toContainText(/sign-in|sign in/i, { timeout: 30_000 });
    await shot(app, "extensions-mcp-needs-sign-in");
    await item.getByRole("button", { name: "Sign in" }).click();
    // The engine's box: the page's address (not opened here); the browser's visit sends a code back to Kyro.
    const box = await app.waitForItem(id, (it) => it.kind === "picker" && !it.fields.resolved && /^Sign in to the MCP server kd-web/.test(String(it.fields.title ?? "")), "the sign-in box", 30_000);
    const text = String(box.fields.title);
    const at = text.indexOf(mcp.origin + "/authorize");
    expect(at, text).toBeGreaterThan(0);
    const address = text.slice(at).split(/\n\s*\n/)[0].replace(/\s+/g, "");
    await expect(page.getByRole("dialog").filter({ hasText: "Sign in to the MCP server kd-web" })).toBeVisible();
    // It says where the sign-in goes: where this home keeps its keys (a throwaway home: its keys.json, never Credential Manager).
    await expect(page.getByRole("dialog").filter({ hasText: "Sign in to the MCP server kd-web" })).toContainText(`Its sign-in is kept in ${keysFile(app)}, never in a settings file.`);
    await shot(app, "extensions-mcp-sign-in-box");
    const r = await fetch(address, { redirect: "manual" });
    expect(r.status).toBe(302);
    const back = r.headers.get("location")!;
    expect(back).toMatch(/^http:\/\/127\.0\.0\.1:\d+\//);
    const done = await fetch(back);
    expect(done.status).toBe(200);
    await expect(item).toContainText(/1 tool/, { timeout: 30_000 });
    await expect(item).toContainText(/signed in/);
    expect(mcp.log).toContain("POST /token");
    // ...and it is there, not in a settings file.
    expect(Object.keys(readJSON<Record<string, string>>(keysFile(app)) ?? {}).some((k) => k.startsWith("mcp:")), "an mcp: entry in keys.json").toBe(true);
    await shot(app, "extensions-mcp-signed-in");

    // Sign out: the sign-in forgotten, the server asks again.
    await sec.getByRole("button", { name: "More for kd-web" }).click();
    await page.getByRole("menuitem", { name: /Sign out/ }).click();
    await expect(item).toContainText(/sign-in|sign in/i, { timeout: 30_000 });
    await expect(item).not.toContainText(/1 tool/);
  } finally {
    await mcp.stop();
  }
});

