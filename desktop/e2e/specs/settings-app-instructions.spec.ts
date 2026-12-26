// Settings › Instructions and memory, and Updates and about, in the real
// window: a line added to your instructions and the project's (in their
// KYRO.md files, and in what the model is given), opened in the editor
// (an editor that only records what it was asked to open), what Kyro
// reads; memory notes added, changed and deleted; guides; Kyro Desktop's
// own update check (Tell me, Install on their own, Off) and an update
// checked and downloaded from a fake release feed (never run);
// "Check this setup"; a bug report; the data folder; the import from a
// fake Kyro Code folder.

import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect } from "../lib/fixtures.ts";
import { until } from "../lib/env.ts";
import { drive, editorOpened, idle, openSettings, readJSON, recordingEditor, releaseFeed, row, said, shot, stub, stubCalls, waitPrefs, waitSettings } from "./settings-lib.ts";

/** Every file under a folder whose text contains s (the window's own
 * folder, logs and caches left out: WebView2 holds files there). */
function filesWith(dir: string, s: string): string[] {
  if (!existsSync(dir)) return [];
  const out: string[] = [];
  const skip = new Set(["desktop", "logs", "cache", "tmp", "run"]);
  const walk = (d: string, top: boolean) => {
    for (const f of readdirSync(d)) {
      if (top && skip.has(f)) continue;
      const p = join(d, f);
      try {
        if (statSync(p).isDirectory()) walk(p, false);
        else if (statSync(p).size < 2_000_000 && readFileSync(p, "utf8").includes(s)) out.push(p);
      } catch {
        /* held by another process */
      }
    }
  };
  walk(dir, true);
  return out;
}

test("instructions: a line added, opened in the editor, what Kyro reads; memory added, changed, deleted; guides", async ({ launch }) => {
  const scratch = join(process.env.KD_RUN_DIR || ".", "editor-" + Date.now().toString(36));
  const ed = recordingEditor(scratch);
  const app = await launch({ prefs: { editor: ed.command }, script: { models: [{ id: "fake-model", context: 131072, loaded: true }], default: { reply: [{ text: "Fake reply to: {{user}}" }] } } });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  mkdirSync(join(app.home.dir, "guides"), { recursive: true });
  writeFileSync(join(app.home.dir, "guides", "kd-deploys.md"), "---\nwhen: prompt\nmatch: [deploy]\n---\nDeploys go through make deploy.\n");
  const sec = await openSettings(app, "instructions", "Instructions and memory");

  // Your instructions: a line, through the engine's own field.
  const yours = sec.locator(".group").filter({ has: page.getByRole("heading", { name: "Your instructions" }) });
  await yours.getByRole("button", { name: "Add a line" }).click();
  await drive(page, [{ title: /./, text: "Always answer in short sentences." }]);
  await until("your KYRO.md written", () => existsSync(join(app.home.dir, "KYRO.md")) && readFileSync(join(app.home.dir, "KYRO.md"), "utf8").includes("Always answer in short sentences."));
  await yours.getByRole("button", { name: "Show what Kyro reads" }).click();
  await expect(yours.locator("pre")).toContainText("Always answer in short sentences.");

  // Opened in the editor (the window's editor pref): the file itself.
  await yours.getByRole("button", { name: "Open in your editor" }).click();
  const opened = await until("the editor started", () => editorOpened(ed.log).at(-1));
  expect(opened.file.toLowerCase()).toBe(join(app.home.dir, "KYRO.md").toLowerCase());
  await expect(yours.getByRole("status")).toContainText("Opened in your editor");

  // This project's instructions.
  const proj = sec.locator(".group").filter({ has: page.getByRole("heading", { name: "This project's instructions" }) });
  await proj.getByRole("button", { name: "Add a line" }).click();
  await drive(page, [{ title: /./, text: "Run make check before saying done." }]);
  await until("the project's KYRO.md written", () => existsSync(join(app.home.project, "KYRO.md")) && readFileSync(join(app.home.project, "KYRO.md"), "utf8").includes("Run make check"));
  await shot(app, "instructions-files");

  // Memory: add, change, delete (asked inline).
  const memory = sec.locator(".group").filter({ has: page.getByRole("heading", { name: "Memory" }) });
  await expect(memory).toContainText("Kyro remembers nothing about this project yet.");
  await memory.getByLabel("A memory").fill("The build uses make, not npm.");
  await memory.getByRole("button", { name: "Add a memory" }).click();
  const note = memory.locator(".item.note").filter({ hasText: "The build uses make, not npm." });
  await expect(note).toBeVisible({ timeout: 20_000 });
  await until("the note saved", () => filesWith(app.home.dir, "The build uses make, not npm.").length > 0);
  await note.getByRole("button", { name: "Change" }).click();
  await memory.getByLabel("The note").fill("The build uses make and Go 1.27.");
  await memory.getByRole("button", { name: "Save" }).click();
  const changed = memory.locator(".item.note").filter({ hasText: "The build uses make and Go 1.27." });
  await expect(changed).toBeVisible({ timeout: 20_000 });
  await until("the note changed", () => filesWith(app.home.dir, "Go 1.27").length > 0 && filesWith(app.home.dir, "not npm").length === 0);
  await shot(app, "instructions-memory");
  await changed.getByRole("button", { name: "Delete" }).click();
  await memory.getByRole("group", { name: "Delete this memory?" }).getByRole("button", { name: "Delete it" }).click();
  await expect(memory.locator(".item.note")).toHaveCount(0, { timeout: 20_000 });
  await until("the note deleted", () => filesWith(app.home.dir, "Go 1.27").length === 0);

  // Guides: the one written, after Reload extensions.
  await page.getByRole("button", { name: "Reload extensions" }).click();
  const guides = sec.locator(".group").filter({ has: page.getByRole("heading", { name: "Guides" }) });
  await expect(guides.locator(".item").filter({ hasText: "kd-deploys" })).toContainText("yours", { timeout: 20_000 });
  await shot(app, "instructions-guides");

  // The model is given both files' lines.
  await page.keyboard.press("Escape");
  await app.sendMessage("deploy it please");
  await app.waitForText("Fake reply to: deploy it please");
  await idle(app, id);
  const req = (await app.fake!.requests()).filter((r) => r.path.endsWith("/chat/completions")).at(-1)!;
  expect(req.system).toContain("Always answer in short sentences.");
  expect(req.system).toContain("Run make check before saying done.");
});

test("updates and about: a newer version from the feed, downloaded and checked; Check this setup; a bug report; the data folder", async ({ launch }) => {
  const feed = await releaseFeed("0.2.0");
  try {
    const app = await launch({ env: { KYRO_DESKTOP_UPDATE_FEED: feed.url } });
    const page = app.page;
    const sec = await openSettings(app, "updates", "Updates and about");
    await expect(sec).toContainText("Kyro Desktop 0.1.0");

    // Updates: Tell me, Install on their own or Off, saved as prefs.updates
    // (what the updater reads at each check); the line says what each does,
    // and the privacy policy opens in the browser (stubbed).
    const updates = row(sec, /^Updates$/);
    const choice = updates.getByRole("radiogroup", { name: "Updates" });
    await expect(choice.getByRole("radio", { name: "Tell me" })).toHaveAttribute("aria-checked", "true");
    await expect(updates).toContainText("every 2 hours, and tells you here");
    await expect(sec.getByText("Not checked since Kyro Desktop started.")).toBeVisible();
    await choice.getByRole("radio", { name: "Off" }).click();
    await said(sec, /^Updates$/);
    await waitPrefs(app, (p) => p.updates === "off");
    await expect(updates).toContainText("asks GitHub only when you press Check now");
    await shot(app, "updates-off");
    await choice.getByRole("radio", { name: "Install on their own" }).click();
    await waitPrefs(app, (p) => p.updates === "auto");
    await expect(updates).toContainText("installs it when you quit");
    await choice.getByRole("radio", { name: "Tell me" }).click();
    await waitPrefs(app, (p) => p.updates === "notify");
    await stub(app, { OpenExternal: null });
    await updates.getByRole("button", { name: "Privacy policy" }).click();
    const opened = await until("the privacy policy opened", async () => (await stubCalls(app, "OpenExternal")).at(-1));
    expect(opened.args[0]).toBe("https://github.com/sirxsniper/kyro-harness/blob/main/docs/PRIVACY.md");

    // Check now: the feed's desktop release (Kyro Code's own release is not it).
    await sec.getByRole("button", { name: "Check now" }).click();
    await expect(sec.getByText("v0.2.0 available")).toBeVisible({ timeout: 20_000 });
    expect(feed.requests).toContain("/releases");
    await expect(page.getByRole("img", { name: "Update available" })).toBeVisible();
    await shot(app, "updates-available");

    // Check this setup: the servers pinged, the model, the tools.
    await row(sec, "Check this setup").getByRole("button", { name: "Check this setup" }).click();
    const report = sec.getByRole("region", { name: "Setup report" });
    await expect(report).toBeVisible({ timeout: 30_000 });
    await expect(report).toContainText("fake");
    await expect(report).toContainText(/Servers/);
    await shot(app, "updates-check-this-setup");

    // A bug report: saved in the data folder, with no keys.
    await row(sec, "Save a bug report").getByRole("button", { name: "Save a bug report" }).click();
    await expect(row(sec, "Save a bug report").getByRole("status")).toContainText(/Saved|bug report/i, { timeout: 20_000 });

    // The data folder: opened as it is (Explorer stubbed).
    await stub(app, { OpenPath: null });
    await row(sec, "Data folder").getByRole("button", { name: "Open" }).click();
    const call = await until("the data folder opened", async () => (await stubCalls(app, "OpenPath")).at(-1));
    expect(String(call.args[0].path).toLowerCase()).toBe(app.home.dir.toLowerCase());

    // Install and restart: downloaded, its checksum checked; from a test feed the installer is only written down.
    const exited = new Promise<void>((r) => app.proc.once("exit", () => r()));
    await sec.getByRole("button", { name: "Install and restart" }).click();
    const marker = join(app.home.dir, "cache", "updates", "installed.txt");
    await until("the installer written down", () => existsSync(marker), 30_000);
    expect(readFileSync(marker, "utf8")).toContain("KyroDesktop-Setup-0.2.0.exe /S");
    expect(existsSync(join(app.home.dir, "cache", "updates", "KyroDesktop-Setup-0.2.0.exe"))).toBe(true);
    expect(feed.requests).toContain("/dl/checksums.txt");
    await Promise.race([exited, new Promise((r) => setTimeout(r, 20_000))]);
    expect(app.proc.exitCode).not.toBeNull(); // the app quit to let the installer run
  } finally {
    await feed.stop();
  }
});

test("import from Kyro Code, from Settings: a fake ~/.kyro read and left as it was", async ({ launch }) => {
  const kyroCode = {
    "settings.json": JSON.stringify({ providers: [{ name: "lab", kind: "openai", base_url: "http://127.0.0.1:47999/v1", preset: "custom" }], model: { provider: "lab", model: "m1" } }, null, 2),
    "KYRO.md": "Always write tests first.\n",
    "commands/kd-imported.md": "Say imported.\n",
  };
  const app = await launch({ kyroCode });
  const before = readFileSync(join(app.home.user, ".kyro", "settings.json"), "utf8");
  const sec = await openSettings(app, "updates");
  // A throwaway home without a feed: this build never checks (no Check
  // now), and the choice is still there to keep.
  await expect(sec).toContainText("Off in this build");
  await expect(sec.getByRole("button", { name: "Check now" })).toHaveCount(0);
  await expect(row(sec, /^Updates$/).getByRole("radiogroup", { name: "Updates" })).toBeVisible();
  await row(sec, "Import from Kyro Code").getByRole("button", { name: "Import from Kyro Code…" }).click();
  const dlg = app.page.getByRole("dialog", { name: "Import from Kyro Code" });
  await expect(dlg).toBeVisible();
  const what = dlg.getByRole("group", { name: "What to import from Kyro Code" });
  await expect(what).toContainText("Servers and keys");
  await expect(what).toContainText("lab");
  // Servers are chosen at first; instructions are not (the design's defaults).
  await what.getByText("Your instructions and memory").click();
  await shot(app, "import-from-settings");
  await dlg.getByRole("button", { name: "Import" }).click();
  await waitSettings(app, (s) => (s.providers ?? []).some((p: any) => p.name === "lab"));
  await until("your instructions copied", () => existsSync(join(app.home.dir, "KYRO.md")) && readFileSync(join(app.home.dir, "KYRO.md"), "utf8").includes("Always write tests first."));
  expect(readFileSync(join(app.home.user, ".kyro", "settings.json"), "utf8")).toBe(before);
  await expect(dlg).toContainText("Server lab");
  await expect(dlg).toContainText("Your instructions (KYRO.md)");
  // The fake server is still the one in use (the import adds, it does not switch).
  const after = readJSON(join(app.home.dir, "settings.json"));
  expect(after.providers.some((p: any) => p.name === "fake")).toBe(true);
  expect(after.model).toEqual({ provider: "fake", model: "fake-model" });
});
