// Settings › Memory in the real window (SPEC 10.4): notes seeded in the
// memory folder (yours, this project's, a machine on a TEST-NET address)
// before the section opens; it opens and lists them with no session; a
// search for "CT 132" finds the note and the machine; a note changed,
// moved to yours and deleted (inline confirm), each in its file; the
// switches write memory and memory_auto; a fake-model script that calls the
// memory tool shows "saved" in the conversation and the note appears in the
// section when the window has the focus again; Share with Kyro Code with
// KYRO_HOME set (the e2e homes set it) shows Kyro Code's folder. A second
// test closes every session first: both sections list with none, and Show
// folder asks the core for memory's folder (made when missing). The core's
// own code answers every request (--desktop-tool memory).
//
// Not run where the owner works: it opens the window (SPEC 10.4, e2e.ps1
// -Grep "settings-app-memory").

import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { test, expect } from "../lib/fixtures.ts";
import { until } from "../lib/env.ts";
import { idle, openSettings, readJSON, settingsFile, shot, waitSettings } from "./settings-lib.ts";
import { catchCalls, caught } from "./session-lib.ts";

const group = (sec: Locator, page: Page, name: string) => sec.locator(".group").filter({ has: page.getByRole("heading", { name, exact: true }) });

/** The memory folder the app uses now (its Memory section's "Kept in"), from the backend itself. */
async function memoryRoot(page: Page): Promise<string> {
  return page.evaluate(async () => {
    const b = (window as unknown as { kdApp: { backend: { memory: (r: unknown) => Promise<{ settings: { where: string } }> } } }).kdApp.backend;
    return (await b.memory({ action: "get_settings" })).settings.where;
  });
}

/** A note file as the store writes one (front matter, then the text). */
function note(dir: string, id: string, fields: Record<string, string>, text: string) {
  mkdirSync(dir, { recursive: true });
  const head = Object.entries(fields).map(([k, v]) => `${k}: ${v}`).join("\n");
  writeFileSync(join(dir, id + ".md"), `---\n${head}\n---\n${text}\n`);
}

/** A machine's file as the store names it (memory/hosts.go hostFile). */
function hostFile(key: string): string {
  const name = [...key.toLowerCase()].map((c) => (/[a-z0-9._#-]/.test(c) ? c : "_")).join("").replace(/^\.+|\.+$/g, "").slice(0, 80);
  return name + "-" + createHash("sha256").update(key).digest("hex").slice(0, 6) + ".json";
}

/** Every file under a folder whose text contains s. */
function filesWith(dir: string, s: string): string[] {
  if (!existsSync(dir)) return [];
  const out: string[] = [];
  const walk = (d: string) => {
    for (const f of readdirSync(d)) {
      const p = join(d, f);
      try {
        if (statSync(p).isDirectory()) walk(p);
        else if (readFileSync(p, "utf8").includes(s)) out.push(p);
      } catch {
        /* held */
      }
    }
  };
  walk(dir);
  return out;
}

test("memory seeded in its folder: listed, searched, changed, moved, deleted; the switches; a note the model saves", async ({ launch }) => {
  const app = await launch({
    // a fake Kyro Code home that Kyro Code made (its settings.json): Kyro Desktop shares its memory
    kyroCode: { "settings.json": "{}\n" },
    script: {
      models: [{ id: "fake-model", context: 131072, loaded: true }],
      turns: [
        {
          name: "remember",
          match: { user: "(?i)^remember" },
          reply: [{ tool: "memory", args: { action: "save", scope: "user", kind: "host", subject: "kd nas", text: "The NAS kd-nas backs up to 192.0.2.30 every night." } }],
        },
        { name: "after", match: { after: "tool" }, reply: [{ text: "Saved it." }] },
      ],
      default: { reply: [{ text: "Fake reply to: {{user}}" }] },
    },
  });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  // the project's slug is its sessions folder's name
  const slug = await until("the session's folder", () => readdirSync(join(app.home.dir, "sessions")).find((d) => d.startsWith("project-")));
  const root = await memoryRoot(page);
  expect(root.toLowerCase()).toBe(join(app.home.user, ".kyro", "memory").toLowerCase()); // shared with the (fake) Kyro Code home
  note(join(root, "user"), "20261228-121500", { kind: "host", subject: "ct132 charades", hosts: "192.0.2.4, ct132", source: "model" }, "The charades page runs in LXC CT 132 on 192.0.2.4.");
  note(join(root, slug), "20261226-091500", { kind: "decision", subject: "theme choice", source: "user" }, "The theme choice is saved on the member's profile.");
  note(join(root, slug), "20261220-101500", { kind: "command", subject: "dev server", source: "user" }, "Use port 8123 for the dev server.");
  const key = "192.0.2.4#ct132";
  mkdirSync(join(root, "hosts"), { recursive: true });
  writeFileSync(
    join(root, "hosts", hostFile(key)),
    JSON.stringify({ key, address: "192.0.2.4", ct: "132", via: "192.0.2.4", users: ["root"], first: "2026-12-27T10:00:00Z", last: "2026-12-28T12:05:00Z", projects: [app.home.project], activity: [{ at: "2026-12-28T12:05:00Z", project: app.home.project, commands: ["pct exec 132 -- systemctl reload nginx"], ok: true }] }, null, 2),
  );

  const sec = await openSettings(app, "memory", "Memory");
  const notes = group(sec, page, "Notes");
  const machines = group(sec, page, "Machines");
  await expect(notes.locator(".item.note")).toHaveCount(3, { timeout: 30_000 });
  await expect(machines.locator(".host-row")).toHaveCount(1);
  await expect(group(sec, page, "Switches")).toContainText(root);
  await shot(app, "memory-seeded");

  // a search: the note saved as ct132 and the container, for "CT 132"
  await notes.getByRole("searchbox", { name: "Search memory" }).fill("CT 132");
  await expect(notes.locator(".item.note")).toHaveCount(1, { timeout: 20_000 });
  await expect(notes.locator(".item.note")).toContainText("LXC CT 132");
  await expect(machines.locator(".host-row")).toContainText("CT 132");
  await notes.getByRole("searchbox", { name: "Search memory" }).fill("");

  // change, move to yours, delete (asked inline): each in its file
  const dev = notes.locator(".item.note").filter({ hasText: "dev server" });
  await dev.getByRole("button", { name: "Change" }).click();
  await notes.getByLabel("The note").fill("Use port 8124 for the dev server.");
  await notes.getByRole("button", { name: "Save", exact: true }).click();
  await until("the note changed", () => filesWith(root, "port 8124").length === 1 && filesWith(root, "port 8123").length <= 1);
  const themeNote = notes.locator(".item.note").filter({ hasText: "theme choice" });
  await themeNote.getByRole("button", { name: "More for this note" }).click();
  await page.getByRole("menuitem", { name: /Move to yours/ }).click();
  await until("the note moved to yours", () => filesWith(join(root, "user"), "member's profile").length === 1);
  const devNow = notes.locator(".item.note").filter({ hasText: "port 8124" });
  await devNow.getByRole("button", { name: "More for this note" }).click();
  await page.getByRole("menuitem", { name: /Delete/ }).click();
  await notes.getByRole("group", { name: "Delete this memory?" }).getByRole("button", { name: "Delete it" }).click();
  await until("the note deleted", () => filesWith(root, "port 8124").length === 0);

  // the switches write memory and memory_auto
  const sws = group(sec, page, "Switches");
  await sws.getByRole("switch", { name: "Automatic saving" }).click();
  await waitSettings(app, (s) => s.memory_auto === "off", "memory_auto off");
  await sws.getByRole("switch", { name: "Automatic saving" }).click();
  await waitSettings(app, (s) => !s.memory_auto, "memory_auto back on");
  await sws.getByRole("switch", { name: "Memory", exact: true }).click();
  await waitSettings(app, (s) => s.memory === "off", "memory off");
  await sws.getByRole("switch", { name: "Memory", exact: true }).click();
  await waitSettings(app, (s) => !s.memory, "memory back on");
  // sharing: on by default with KYRO_HOME set, the folder Kyro Code's
  await expect(sws.getByRole("switch", { name: "Share with Kyro Code" })).toHaveAttribute("aria-checked", "true");

  // the model saves a note in a conversation: "saved" there, and the section shows it on the window's next focus
  await page.keyboard.press("Escape");
  // memory and automatic saving were switched in this session's settings: a new conversation takes them
  await app.command(id, { type: "run_command", name: "new" });
  await app.sendMessage("remember the NAS backup");
  await app.waitForText("Saved it.");
  await expect(page.getByText(/saved ·/).first()).toBeVisible();
  await idle(app, id);
  const sec2 = await openSettings(app, "memory");
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(group(sec2, page, "Notes").locator(".item.note").filter({ hasText: "kd nas" })).toBeVisible({ timeout: 20_000 });
  await shot(app, "memory-after-model");
  expect(readJSON(settingsFile(app))?.share_with_kyro_code).not.toBe(false);
});

test("Settings › Memory and Skills list with no session open, and Show folder makes memory's folder first", async ({ launch }) => {
  const app = await launch({ script: { models: [{ id: "fake-model", context: 131072, loaded: true }], default: { reply: [{ text: "Fake reply to: {{user}}" }] } } });
  const page = app.page;
  const root = await memoryRoot(page);
  note(join(root, "user"), "20261228-121500", { kind: "host", subject: "ct132 charades", hosts: "192.0.2.4, ct132", source: "model" }, "The charades page runs in LXC CT 132 on 192.0.2.4.");
  // every session closed: the sections ask the core's program, which needs none
  await page.evaluate(async () => {
    type B = { sessions: () => Promise<{ id: string }[]>; closeSession: (id: string, force: boolean) => Promise<unknown> };
    const b = (window as unknown as { kdApp: { backend: B } }).kdApp.backend;
    for (const s of await b.sessions()) await b.closeSession(s.id, true);
  });
  await until("no session", async () => (await app.sessions()).length === 0);
  const sec = await openSettings(app, "memory", "Memory");
  await expect(group(sec, page, "Notes").locator(".item.note").filter({ hasText: "ct132 charades" })).toBeVisible({ timeout: 30_000 });
  const sk = await openSettings(app, "skills", "Skills");
  await expect(group(sk, page, "Your skills").getByRole("switch").first()).toBeVisible({ timeout: 30_000 });
  await shot(app, "no-session");
  // Show folder: the core's own path to memory's folder (engine_file memory, which makes it when missing), never a
  // path that may not be there; caught here, so no Explorer window opens
  const mem = await openSettings(app, "memory");
  await catchCalls(app, { OpenEngineFile: root, OpenPath: null });
  await group(mem, page, "Switches").getByRole("button", { name: "Show folder" }).click();
  await expect.poll(async () => (await caught(app, "OpenEngineFile")).length).toBe(1);
  expect((await caught(app, "OpenEngineFile"))[0].args[0]).toMatchObject({ which: "memory" });
  expect(await caught(app, "OpenPath")).toHaveLength(0);
  await expect(group(mem, page, "Switches").locator(".saved.error")).toHaveCount(0);
});
