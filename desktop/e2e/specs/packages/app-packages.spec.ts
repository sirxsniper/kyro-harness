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
import { existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { basename, dirname, join } from "node:path";
import { test, expect, type App } from "../../lib/fixtures.ts";
import { FakeModel } from "../../lib/fake.ts";
import { removeDir, scratch, until } from "../../lib/env.ts";
import { openSettings, row, shot } from "../settings-lib.ts";

const pkg = process.env.KD_PACKAGE_DIR ?? "";

/**
 * Removes a test install whatever point its test stopped at: the apps that
 * run from it quit first (Windows holds a running program's folder; a
 * failed test's window is attached before), its uninstaller run when it is
 * still there, its test registry key (HKCU\Software\KyroDesktopTest\<its
 * folder's name>) deleted, then its folder. A check that failed part way
 * thus leaves nothing installed.
 */
async function removeInstall(root: string, env: NodeJS.ProcessEnv, apps: App[], passed: boolean): Promise<void> {
  for (const [i, a] of [...apps.entries()].reverse()) {
    if (!passed && a.proc.exitCode === null) {
      try {
        await test.info().attach(`install-screen-${i}.png`, { body: await a.page.screenshot(), contentType: "image/png" });
      } catch {
        /* the window may be gone */
      }
    }
    await a.quit({ keep: true }).catch(() => undefined);
  }
  const uninstaller = join(root, "Programs", "Kyro Desktop", "Uninstall Kyro Desktop.exe");
  if (existsSync(uninstaller)) spawnSync(uninstaller, ["/uninstall", "/S"], { env, timeout: 60_000, windowsHide: true });
  const key = `HKCU\\Software\\KyroDesktopTest\\${basename(root)}`;
  if (spawnSync("reg", ["query", key], { windowsHide: true }).status === 0) spawnSync("reg", ["delete", key, "/f"], { windowsHide: true });
  await removeDir(root);
}

/** Every file under a folder. */
function filesUnder(dir: string): string[] {
  if (!existsSync(dir)) return [];
  return readdirSync(dir).flatMap((f) => {
    const p = join(dir, f);
    return statSync(p).isDirectory() ? filesUnder(p) : [p];
  });
}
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

// The last release's installer (KD_PREVIOUS_SETUP, e.g. desktop-v0.1.0's
// KyroDesktop-Setup-x64.exe) is installed with a desktop shortcut, then this
// one silently over it, as the updater runs it: the shortcut stays and points
// at the app, the uninstall entry says the new version, the app runs it.
// What the last release kept in its home (memory notes, yours and a
// project's, and a plugin with a skill) is there after it: the notes merged
// into the (fake) Kyro Code memory once, never twice, nothing lost.
test("an update over the last release keeps the desktop shortcut and runs the new version", async ({ launch }) => {
  test.setTimeout(240_000);
  const setup = find(/^KyroDesktop-Setup-.*\.exe$/i);
  const previous = process.env.KD_PREVIOUS_SETUP ?? "";
  test.skip(!setup || !previous || !existsSync(previous), "needs the installer in KD_PACKAGE_DIR and the last release's in KD_PREVIOUS_SETUP");
  const root = scratch("update-");
  const env = { ...process.env, KD_SETUP_TEST_ROOT: root };
  const dir = join(root, "Programs", "Kyro Desktop");
  const exe = join(dir, "kyro-desktop.exe");
  const lnk = join(root, "Desktop", "Kyro Desktop.lnk");
  const key = `HKCU\\Software\\KyroDesktopTest\\${root.split(/[\\/]/).pop()}\\Uninstall\\KyroDesktop`;
  const registered = () => /DisplayVersion\s+REG_SZ\s+(\S+)/.exec(spawnSync("reg", ["query", key, "/v", "DisplayVersion"], { encoding: "utf8", windowsHide: true }).stdout ?? "")?.[1] ?? "";
  const target = (link: string) =>
    spawnSync("powershell.exe", ["-NoProfile", "-NonInteractive", "-Command", `(New-Object -ComObject WScript.Shell).CreateShortcut('${link}').TargetPath`], { encoding: "utf8", windowsHide: true }).stdout.trim();
  const shown = async (app: Awaited<ReturnType<typeof launch>>) => {
    const sec = await openSettings(app, "updates", "Updates and about");
    return /Kyro Desktop (\d+\.\d+\.\d+\S*)/.exec((await sec.textContent()) ?? "")?.[1] ?? "";
  };
  const fake = await FakeModel.start(script);
  const apps: App[] = [];
  let passed = false;
  try {
    // The last release, with a desktop shortcut, used once.
    let r = spawnSync(previous, ["/S", "/desktop"], { env, timeout: 120_000, windowsHide: true });
    expect(r.status, String(r.stderr)).toBe(0);
    expect(existsSync(lnk), "the last release's desktop shortcut").toBe(true);
    const old = registered();
    expect(old).toMatch(/^\d+\.\d+\.\d+/);
    const first = await launch({ exe, fake, script });
    apps.push(first);
    await first.sendMessage("package before the update");
    await first.waitForText("Reply from a packaged app to: package before the update");
    expect(await shown(first)).toBe(old);
    await first.quit({ keep: true });
    // What 0.1.2 kept in its own home: memory notes (yours and a project's) and a plugin with a skill.
    const mine = join(first.home.dir, "memory");
    const seeded = {
      [join(mine, "user", "20261201-090000.md")]: "---\nkind: host\nsubject: kd pkg nas\nsource: user\n---\nThe NAS kd-pkg-nas backs up to 192.0.2.30 every night.\n",
      [join(mine, "project-0a1b2c3d", "20261201-090100.md")]: "---\nkind: decision\nsubject: kd pkg theme\nsource: user\n---\nThe kd-pkg theme is saved on the member's profile.\n",
      [join(first.home.dir, "plugins", "kd-pkg-plugin", "plugin.json")]: JSON.stringify({ name: "kd-pkg-plugin", version: "1.0.0" }) + "\n",
      [join(first.home.dir, "plugins", "kd-pkg-plugin", "skills", "kd-pkg-skill", "SKILL.md")]: "---\nname: kd-pkg-skill\ndescription: A skill kept across the update.\n---\nBody.\n",
      // Kyro Code is on this computer (the settings.json it makes): 0.1.3 shares with its home only then
      [join(first.home.user, ".kyro", "settings.json")]: "{}\n",
    };
    for (const [f, text] of Object.entries(seeded)) {
      mkdirSync(dirname(f), { recursive: true });
      writeFileSync(f, text);
    }

    // This release over it, silently (no /desktop), as the updater runs it.
    r = spawnSync(join(pkg, setup!), ["/S"], { env, timeout: 120_000, windowsHide: true });
    expect(r.status, String(r.stderr)).toBe(0);
    const now = registered();
    expect(now).not.toBe(old);
    expect(existsSync(lnk), "the desktop shortcut kept").toBe(true);
    expect(target(lnk).toLowerCase()).toBe(exe.toLowerCase());
    expect(existsSync(join(root, "StartMenu", "Kyro Desktop.lnk"))).toBe(true);

    // The updated app starts in the same home and runs the new version.
    const again = await launch({ exe, fake, home: first.home });
    apps.push(again);
    await again.sendMessage("package after the update");
    await again.waitForText("Reply from a packaged app to: package after the update");
    expect(await shown(again)).toBe(now);
    // 0.1.3 shares memory with (the fake) Kyro Code: Kyro Desktop's notes were merged into Kyro Code's memory once,
    // nothing lost (its own kept too), the plugin and its skill still there
    const shared = join(again.home.user, ".kyro", "memory");
    const withText = (dir: string, t: string) => filesUnder(dir).filter((f) => readFileSync(f, "utf8").includes(t));
    await until("the notes merged into Kyro Code's memory", () => withText(shared, "kd-pkg-nas").length === 1, 30_000, 250);
    expect(withText(shared, "kd-pkg theme is saved")).toHaveLength(1);
    expect(withText(mine, "kd-pkg-nas")).toHaveLength(1);
    expect(existsSync(join(mine, ".shared"))).toBe(true);
    const list = (await again.call<{ skills: { name: string }[] }>("SkillList", {})).skills.map((s) => s.name);
    expect(list).toContain("kd-pkg-skill");
    await again.quit({ keep: true });
    // a second start merges nothing again
    const third = await launch({ exe, fake, home: first.home });
    apps.push(third);
    await third.sendMessage("package after the second start");
    await third.waitForText("Reply from a packaged app to: package after the second start");
    expect(withText(shared, "kd-pkg-nas")).toHaveLength(1);
    expect(withText(shared, "kd-pkg theme is saved")).toHaveLength(1);
    await third.quit({ keep: true });

    // The uninstaller removes the updated install, its desktop shortcut too.
    const u = spawnSync(join(dir, "Uninstall Kyro Desktop.exe"), ["/uninstall", "/S"], { env, timeout: 60_000, windowsHide: true });
    expect(u.status).toBe(0);
    await until("the install folder gone", () => !existsSync(dir), 30_000, 250);
    expect(existsSync(lnk)).toBe(false);
    expect(existsSync(join(root, "StartMenu", "Kyro Desktop.lnk"))).toBe(false);
    expect(spawnSync("reg", ["query", key], { encoding: "utf8", windowsHide: true }).status).not.toBe(0);
    passed = true;
  } finally {
    // Never left installed: a check that failed part way still quits the updated app and uninstalls it.
    await removeInstall(root, env, apps, passed);
    await fake.stop();
  }
});

test("the installer installs, the installed app runs, the uninstaller removes it", async ({ launch }) => {
  const setup = find(/^KyroDesktop-Setup-.*\.exe$/i);
  test.skip(!setup, "no installer in KD_PACKAGE_DIR (scripts/package.ps1)");
  const root = scratch("setup-");
  const env = { ...process.env, KD_SETUP_TEST_ROOT: root };
  const apps: App[] = [];
  let passed = false;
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
      apps.push(app);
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
    passed = true;
  } finally {
    await removeInstall(root, env, apps, passed);
  }
});
