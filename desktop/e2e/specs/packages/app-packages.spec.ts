// The two downloads, as made by scripts/package.ps1 (KD_PACKAGE_DIR points
// at them; skipped otherwise): the portable app runs a session on the core
// it carries, and the installer installs, the installed app runs, and the
// uninstaller removes it all. The installer runs with KD_SETUP_TEST_ROOT,
// so its folders are the test's and its registry keys are under
// HKCU\Software\KyroDesktopTest: nothing is installed for real.

import { spawnSync } from "node:child_process";
import { existsSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { test, expect } from "../../lib/fixtures.ts";
import { removeDir, scratch, until } from "../../lib/env.ts";

const pkg = process.env.KD_PACKAGE_DIR ?? "";
const find = (re: RegExp) => (pkg && existsSync(pkg) ? readdirSync(pkg).find((f) => re.test(f)) : undefined);
const script = {
  models: [{ id: "fake-model", context: 131072 }],
  turns: [{ match: { user: "^package" }, reply: [{ text: "Reply from a packaged app to: {{user}}" }] }],
};

test("the portable app runs a session on the core it carries", async ({ launch }) => {
  const portable = find(/^KyroDesktop-(x64|.*-portable)\.exe$/i);
  test.skip(!portable, "no portable app in KD_PACKAGE_DIR (scripts/package.ps1)");
  const app = await launch({ exe: join(pkg, portable!), script });
  await app.sendMessage("package check");
  await app.waitForText("Reply from a packaged app to: package check");
  const cores = readdirSync(join(app.home.dir, "bin")).filter((f) => /^core-.*\.exe$/.test(f));
  expect(cores).toHaveLength(1);
});

test("the installer installs, the installed app runs, the uninstaller removes it", async ({ launch }) => {
  const setup = find(/^KyroDesktop-Setup-.*\.exe$/i);
  test.skip(!setup, "no installer in KD_PACKAGE_DIR (scripts/package.ps1)");
  const root = scratch("setup-");
  const env = { ...process.env, KD_SETUP_TEST_ROOT: root };
  try {
    const r = spawnSync(join(pkg, setup!), ["/S"], { env, timeout: 120_000, windowsHide: true });
    expect(r.status, String(r.stderr)).toBe(0);
    const dir = join(root, "Programs", "Kyro Desktop");
    for (const f of ["kyro-desktop.exe", "kyro-desktop-core.exe", "Uninstall Kyro Desktop.exe"]) expect(existsSync(join(dir, f)), f).toBe(true);
    expect(existsSync(join(root, "StartMenu", "Kyro Desktop.lnk"))).toBe(true);
    const key = `HKCU\\Software\\KyroDesktopTest\\${root.split(/[\\/]/).pop()}\\Uninstall\\KyroDesktop`;
    const q = spawnSync("reg", ["query", key, "/v", "DisplayName"], { encoding: "utf8", windowsHide: true });
    expect(q.stdout).toContain("Kyro Desktop");

    // The installed app runs a session.
    const app = await launch({ exe: join(dir, "kyro-desktop.exe"), script });
    await app.sendMessage("package installed");
    await app.waitForText("Reply from a packaged app to: package installed");
    await app.quit();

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
