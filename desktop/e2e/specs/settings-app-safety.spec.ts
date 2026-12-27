// Settings › Permissions and safety, in the real window: the default mode,
// a permission rule made by a card's "don't ask again" listed and removed,
// what is always asked, trusted folders, the disaster block, the sandbox
// and its folders, reserved ports, and secrets typed into the chat kept
// from the model. Each change is checked in the file it belongs to.

import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect } from "../lib/fixtures.ts";
import type { Script } from "../lib/fake.ts";
import { until } from "../lib/env.ts";
import { idle, openSettings, readJSON, row, said, settled, shot, stub, waitSettings } from "./settings-lib.ts";

const script: Script = {
  models: [{ id: "fake-model", context: 131072, loaded: true }],
  turns: [
    { name: "write", match: { user: "(?i)^write" }, reply: [{ tool: "write_file", args: { file_path: "notes.txt", content: "one\n" } }] },
    { name: "after", match: { after: "tool" }, reply: [{ text: "Done: {{tool_result}}" }] },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

test("mode, a rule from a card's don't-ask-again, always asked, trusted folders", async ({ launch }) => {
  const app = await launch({ script, git: true });
  const page = app.page;
  const id = (await app.sessions())[0].id;

  // A card answered "don't ask again" adds a rule for this project.
  await app.sendMessage("write the notes");
  const always = page.getByRole("radio").filter({ hasText: /don.t ask again/i }).first();
  await always.waitFor({ timeout: 20_000 });
  await page.waitForTimeout(700);
  await always.click();
  await app.waitForText("Done:");
  await idle(app, id);
  expect(readFileSync(join(app.home.project, "notes.txt"), "utf8")).toBe("one\n");
  const local = join(app.home.project, ".kyro", "settings.local.json");
  const allowed = (f: string): string[] => readJSON(f)?.permissions?.allow ?? [];
  const rulesFile = await until("the rule saved", () => [local, join(app.home.project, ".kyro", "settings.json"), join(app.home.dir, "settings.json")].find((f) => allowed(f).length > 0));
  expect(allowed(rulesFile).join(" ")).toMatch(/edit|write|notes/i);

  const sec = await openSettings(app, "safety", "Permissions and safety");
  const table = sec.getByRole("table", { name: "Permission rules" });
  await expect(table.getByRole("row")).toHaveCount(2, { timeout: 20_000 });
  await expect(table).toContainText("allow");
  await expect(sec.locator(".meta").filter({ hasText: /this project/ })).toContainText("1 this project");
  await shot(app, "safety-rules");

  // Always asked: the eight things, even in Bypass.
  await expect(sec.locator("ul.ask li")).toHaveCount(8);

  // Remove the rule.
  await table.getByRole("button", { name: /^Remove the rule:/ }).click();
  await until("the rule removed", () => allowed(rulesFile).length === 0);
  await expect(sec.getByText("No rules yet")).toBeVisible({ timeout: 20_000 });

  // Add a rule: a command's start, denied, shared with the project: read back in words, saved in .kyro/settings.json, listed.
  await sec.getByRole("button", { name: "Add a rule" }).click();
  await sec.getByPlaceholder("docker compose up").fill("git push");
  await sec.getByRole("radiogroup", { name: "Effect" }).getByRole("radio", { name: "Deny" }).click();
  await sec.getByLabel("Scope").selectOption("project");
  await expect(sec.getByText(/Reads as: Run\s*git push\s*· deny · this project/)).toBeVisible();
  await sec.getByRole("button", { name: "Add the rule" }).click();
  const shared = join(app.home.project, ".kyro", "settings.json");
  await until("the rule added", () => existsSync(shared) && (readJSON(shared)?.permissions?.deny ?? []).includes("run_shell_command(git push*)"));
  await expect(table).toContainText("git push", { timeout: 20_000 });
  await expect(table).toContainText("deny");

  // The default mode: saved, and this session takes it.
  const mode = sec.getByRole("radiogroup", { name: "Default mode" });
  await mode.getByRole("radio", { name: "Auto" }).click();
  await waitSettings(app, (s) => s.mode === "auto");
  await settled(mode);
  await expect(mode.getByRole("radio", { name: "Auto" })).toHaveAttribute("aria-checked", "true");
  await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("auto");
  await said(sec, "Default mode");
  await mode.getByRole("radio", { name: "Ask" }).click();
  await waitSettings(app, (s) => s.mode === "ask" || !s.mode);

  // Trusted folders: the project; Stop trusting takes it off the list.
  const trusted = sec.locator(".item.slim").filter({ hasText: app.home.project });
  await expect(trusted).toBeVisible();
  await shot(app, "safety-trusted");
  await trusted.getByRole("button", { name: "Stop trusting" }).click();
  await until("the folder no longer trusted", () => !readFileSync(join(app.home.dir, "trusted.json"), "utf8").toLowerCase().includes(JSON.stringify(app.home.project).slice(1, -1).toLowerCase()));
  await expect(sec.locator(".item.slim").filter({ hasText: app.home.project })).toHaveCount(0, { timeout: 20_000 });
});

test("the disaster block, the sandbox and its folders, reserved ports", async ({ launch }) => {
  const app = await launch({ script });
  const sec = await openSettings(app, "safety");

  // The disaster block in Bypass.
  const block = sec.getByRole("switch", { name: "Disaster block in Bypass mode" });
  await expect(block).toHaveAttribute("aria-checked", "true");
  await block.click();
  await waitSettings(app, (s) => s.allow_disasters_in_full === true);
  await expect(block).toHaveAttribute("aria-checked", "false", { timeout: 20_000 });
  await expect(row(sec, "Disaster block in Bypass mode")).toContainText("Bypass can do anything");
  await settled(block);
  await block.click();
  await waitSettings(app, (s) => !s.allow_disasters_in_full);
  await settled(block);

  // The sandbox, and a folder sandboxed commands may write to (the folder picker answered).
  const sandbox = sec.getByRole("radiogroup", { name: "Sandbox" });
  await sandbox.getByRole("radio", { name: "On" }).click();
  await waitSettings(app, (s) => s.sandbox === "on");
  await settled(sandbox);
  const extra = join(app.home.root, "shared-out");
  await stub(app, { PickFolder: extra });
  await row(sec, "Extra folders").getByRole("button", { name: "Add a folder…" }).click();
  await waitSettings(app, (s) => (s.sandbox_write ?? []).some((f: string) => f.toLowerCase() === extra.toLowerCase()));
  await expect(row(sec, "Extra folders")).toContainText(extra, { timeout: 20_000 });
  await shot(app, "safety-sandbox");
  await row(sec, "Extra folders").getByRole("button", { name: `Remove ${extra}` }).click();
  await waitSettings(app, (s) => !(s.sandbox_write ?? []).length);
  await settled(sandbox);
  await sandbox.getByRole("radio", { name: "Off" }).click();
  await waitSettings(app, (s) => s.sandbox !== "on");

  // Reserved ports: one added, a wrong one refused, one removed.
  const ports = row(sec, "Reserved ports");
  await expect(ports.locator(".fchip")).toHaveCount(0);
  await sec.getByLabel("Reserved ports").fill("not-a-port");
  await ports.getByRole("button", { name: "Add" }).click();
  await expect(ports).toContainText("A port, or a range");
  await sec.getByLabel("Reserved ports").fill("47123");
  await ports.getByRole("button", { name: "Add" }).click();
  await waitSettings(app, (s) => JSON.stringify(s.reserved_ports ?? "").includes("47123"));
  await expect(ports).toContainText("47123");
  // As every row (spec 8j): "Saved" beside it, and its amber note on when it applies.
  await expect(ports.getByRole("status")).toContainText("Saved");
  await expect(ports).toContainText("Applies from a session's next start");
  await shot(app, "safety-ports");
  await ports.getByRole("button", { name: "Remove port 47123" }).click();
  await waitSettings(app, (s) => !JSON.stringify(s.reserved_ports ?? "").includes("47123"));
  await expect(ports).not.toContainText("47123");
});

test("secrets: a password typed into the chat never reaches the model", async ({ launch }) => {
  const app = await launch({ script });
  const id = (await app.sessions())[0].id;
  await app.sendMessage("my password is Hunter2-Zebra-77 and the token is ghp_abcdefghijklmnopqrstuvwxyz0123456789");
  await app.waitForText("Fake reply to:");
  await idle(app, id);
  const req = (await app.fake!.chats()).at(-1)!;
  expect(req.user).toContain("$KYRO_SECRET_1");
  expect(req.user).toContain("$KYRO_SECRET_2");
  expect(JSON.stringify(await app.fake!.requests())).not.toContain("Hunter2-Zebra-77");
  expect(JSON.stringify(await app.fake!.requests())).not.toContain("ghp_abcdefghijklmnopqrstuvwxyz0123456789");
  // Nor any file in the session's folder of conversations.
  const sessions = join(app.home.dir, "sessions");
  if (existsSync(sessions)) {
    const { readdirSync, statSync } = await import("node:fs");
    const walk = (d: string): string[] => readdirSync(d).flatMap((f) => (statSync(join(d, f)).isDirectory() ? walk(join(d, f)) : [join(d, f)]));
    for (const f of walk(sessions)) expect(readFileSync(f, "utf8"), f).not.toContain("Hunter2-Zebra-77");
  }
  await shot(app, "safety-secrets");
});
