// The two downloads, as made by scripts/package.ps1 (KD_PACKAGE_DIR points
// at them; skipped otherwise): the portable app runs a session on the core
// it carries, and the installer installs, the installed app runs, and the
// uninstaller removes it all; the installed app finds a newer release on a
// fake feed named as a release names its downloads (KyroDesktop-Setup-x64.exe,
// checksums.txt), downloads and checks it, and only writes down the
// installer it would run. The installer's /noupdates turns the app's
// update check off in its prefs, and a silent install over it keeps that;
// the portable app shows Updates as not applicable. The installer runs
// with KD_SETUP_TEST_ROOT, so its folders are the test's and its registry
// keys are under HKCU\Software\KyroDesktopTest: nothing is installed for
// real.

import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { createServer } from "node:http";
import { join } from "node:path";
import { test, expect } from "../../lib/fixtures.ts";
import { removeDir, scratch, until } from "../../lib/env.ts";
import { openSettings, row, shot } from "../settings-lib.ts";

const pkg = process.env.KD_PACKAGE_DIR ?? "";
const find = (re: RegExp) => (pkg && existsSync(pkg) ? readdirSync(pkg).find((f) => re.test(f)) : undefined);
const script = {
  models: [{ id: "fake-model", context: 131072 }],
  turns: [{ match: { user: "^package" }, reply: [{ text: "Reply from a packaged app to: {{user}}" }] }],
};

// releaseFeed is GitHub's releases list with one newer Kyro Desktop: its
// installer (a few bytes, never run) and the checksums file.
async function releaseFeed(version: string) {
  const setup = Buffer.from("not a real installer: the packages spec's feed\n");
  const name = "KyroDesktop-Setup-x64.exe";
  const sums = `${createHash("sha256").update(setup).digest("hex")}  ${name}\n${"1".repeat(64)}  KyroDesktop-x64.exe\n`;
  let origin = "";
  const server = createServer((req, res) => {
    const path = (req.url ?? "/").split("?")[0];
    if (path === "/releases") {
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify([{ tag_name: "desktop-v" + version, draft: false, prerelease: false, body: "Newer.", html_url: origin + "/notes", assets: [
        { name: "KyroDesktop-x64.exe", browser_download_url: origin + "/dl/portable", size: 5 },
        { name, browser_download_url: origin + "/dl/" + name, size: setup.length },
        { name: "checksums.txt", browser_download_url: origin + "/dl/checksums.txt", size: sums.length },
      ] }]));
    } else if (path === "/dl/" + name) {
      res.writeHead(200, { "content-length": String(setup.length) });
      res.end(setup);
    } else if (path === "/dl/checksums.txt") {
      res.end(sums);
    } else {
      res.writeHead(404);
      res.end();
    }
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", () => r()));
  const a = server.address();
  origin = `http://127.0.0.1:${typeof a === "object" && a ? a.port : 0}`;
  return { url: origin + "/releases", stop: () => new Promise<void>((r) => server.close(() => r())) };
}

test("the portable app runs a session on the core it carries", async ({ launch }) => {
  const portable = find(/^KyroDesktop-(x64|.*-portable)\.exe$/i);
  test.skip(!portable, "no portable app in KD_PACKAGE_DIR (scripts/package.ps1)");
  const app = await launch({ exe: join(pkg, portable!), script });
  await app.sendMessage("package check");
  await app.waitForText("Reply from a packaged app to: package check");
  const cores = readdirSync(join(app.home.dir, "bin")).filter((f) => /^core-.*\.exe$/.test(f));
  expect(cores).toHaveLength(1);

  // It never updates itself: Updates is not applicable, and there is nothing to check.
  const sec = await openSettings(app, "updates", "Updates and about");
  const updates = row(sec, /^Updates$/);
  await expect(updates).toContainText("Not applicable");
  await expect(updates).toContainText("portable app never checks and does not update itself");
  await expect(updates.getByRole("radiogroup")).toHaveCount(0);
  await expect(sec.getByRole("button", { name: "Check now" })).toHaveCount(0);
  await shot(app, "updates-portable");
});

test("the installer installs, the installed app runs, the uninstaller removes it", async ({ launch }) => {
  const setup = find(/^KyroDesktop-Setup-.*\.exe$/i);
  test.skip(!setup, "no installer in KD_PACKAGE_DIR (scripts/package.ps1)");
  const root = scratch("setup-");
  const env = { ...process.env, KD_SETUP_TEST_ROOT: root };
  try {
    // Silent, with the update check off (/noupdates): the app's prefs say so.
    const prefs = join(root, "Roaming", "Kyro Desktop", "desktop", "prefs.json");
    const r = spawnSync(join(pkg, setup!), ["/S", "/noupdates"], { env, timeout: 120_000, windowsHide: true });
    expect(r.status, String(r.stderr)).toBe(0);
    const dir = join(root, "Programs", "Kyro Desktop");
    for (const f of ["kyro-desktop.exe", "kyro-desktop-core.exe", "Uninstall Kyro Desktop.exe"]) expect(existsSync(join(dir, f)), f).toBe(true);
    expect(existsSync(join(root, "StartMenu", "Kyro Desktop.lnk"))).toBe(true);
    const key = `HKCU\\Software\\KyroDesktopTest\\${root.split(/[\\/]/).pop()}\\Uninstall\\KyroDesktop`;
    const q = spawnSync("reg", ["query", key, "/v", "DisplayName"], { encoding: "utf8", windowsHide: true });
    expect(q.stdout).toContain("Kyro Desktop");
    expect(JSON.parse(readFileSync(prefs, "utf8")).updates).toBe("off");

    // A silent install over it (as the app's own update runs it) keeps that choice.
    const again = spawnSync(join(pkg, setup!), ["/S"], { env, timeout: 120_000, windowsHide: true });
    expect(again.status, String(again.stderr)).toBe(0);
    expect(existsSync(join(dir, "kyro-desktop.exe"))).toBe(true);
    expect(JSON.parse(readFileSync(prefs, "utf8")).updates).toBe("off");

    // The installed app runs a session, and finds a newer release (a
    // development package's updater is off: that part is skipped).
    const feed = await releaseFeed("99.0.0");
    try {
      const app = await launch({ exe: join(dir, "kyro-desktop.exe"), script, env: { KYRO_DESKTOP_UPDATE_FEED: feed.url } });
      await app.sendMessage("package installed");
      await app.waitForText("Reply from a packaged app to: package installed");
      const sec = await openSettings(app, "updates", "Updates and about");
      await expect(row(sec, /^Updates$/).getByRole("radiogroup", { name: "Updates" })).toBeVisible();
      const version = /Kyro Desktop (\d+\.\d+\.\d+\S*)/.exec((await sec.textContent()) ?? "")?.[1] ?? "";
      if (/^\d+\.\d+\.\d+$/.test(version)) {
        await sec.getByRole("button", { name: "Check now" }).click();
        await expect(sec.getByText("v99.0.0 available")).toBeVisible({ timeout: 20_000 });
        const exited = new Promise<void>((r) => app.proc.once("exit", () => r()));
        await sec.getByRole("button", { name: "Install and restart" }).click();
        const marker = join(app.home.dir, "cache", "updates", "installed.txt");
        await until("the installer written down", () => existsSync(marker), 30_000);
        expect(readFileSync(marker, "utf8")).toContain("KyroDesktop-Setup-x64.exe /S");
        await Promise.race([exited, new Promise((r) => setTimeout(r, 20_000))]);
        expect(app.proc.exitCode).not.toBeNull();
      } else {
        test.info().annotations.push({ type: "skipped", description: `the update check (a development package, ${version})` });
        await app.quit();
      }
    } finally {
      await feed.stop();
    }

    // The uninstaller (silent) removes the folder, the entry and the keys.
    const u = spawnSync(join(dir, "Uninstall Kyro Desktop.exe"), ["/uninstall", "/S"], { env, timeout: 60_000, windowsHide: true });
    expect(u.status).toBe(0);
    await until("the install folder gone", () => !existsSync(dir), 30_000, 250);
    expect(existsSync(join(root, "StartMenu", "Kyro Desktop.lnk"))).toBe(false);
    const gone = spawnSync("reg", ["query", key], { encoding: "utf8", windowsHide: true });
    expect(gone.status).not.toBe(0);
  } finally {
    await removeDir(root);
  }
});
