// Playwright fixtures for Kyro Desktop's specs:
//
//   import { test, expect } from "../../lib/fixtures.ts";
//
//   test("…", async ({ launch }) => {
//     const app = await launch({ script: { … } });   // a throwaway home, a fake server, the real window
//     await app.sendMessage("hello");
//     await app.waitForText("Hello!");
//   });
//
// Every app a test launched is quit when it ends (its throwaway folder
// removed); on a failure its screenshot, screen text, backend events and
// logs are attached to the test's results first. Mock specs use `mockURL`:
// the frontend with its mock backend, served by Vite for the worker.

import { test as base, expect } from "@playwright/test";
import { spawn, type ChildProcess } from "node:child_process";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { App, type LaunchOptions } from "./app.ts";
import { desktopDir, freePort, until } from "./env.ts";

export { expect, App };
export type { LaunchOptions };

type TestFixtures = {
  /** Starts the real app (each test's own throwaway home); quit when the test ends. */
  launch: (o?: LaunchOptions) => Promise<App>;
  /** One app started with the defaults: a fake server, the project open. */
  app: App;
};
type WorkerFixtures = {
  /** The frontend with its mock backend (npm run mock), for mock specs. */
  mockURL: string;
};

export const test = base.extend<TestFixtures, WorkerFixtures>({
  launch: async ({}, use, testInfo) => {
    const apps: App[] = [];
    await use(async (o = {}) => {
      const a = await App.launch({ name: testInfo.title, shots: testInfo.outputPath("shots"), ...o });
      apps.push(a);
      return a;
    });
    const failed = testInfo.status !== testInfo.expectedStatus;
    // Newest first: an app started again in an earlier one's home goes before that home is removed.
    for (const [i, a] of [...apps.entries()].reverse()) {
      if (failed) {
        try {
          await testInfo.attach(`screen-${i}.png`, { body: await a.page.screenshot(), contentType: "image/png" });
          await testInfo.attach(`screen-${i}.txt`, { body: await a.screenText(), contentType: "text/plain" });
          await testInfo.attach(`events-${i}.json`, { body: JSON.stringify(await a.events(), null, 1).slice(-2_000_000), contentType: "application/json" });
        } catch {
          /* the window may be gone */
        }
        for (const log of logsOf(a)) await testInfo.attach(`log-${i}-${log.name}`, { body: log.text, contentType: "text/plain" });
        if (a.fake) await testInfo.attach(`fake-requests-${i}.json`, { body: JSON.stringify(await a.fake.requests().catch(() => []), null, 1), contentType: "application/json" });
      }
      await a.quit({ keep: failed && process.env.KD_KEEP === "1" });
    }
  },
  app: async ({ launch }, use) => {
    await use(await launch());
  },
  mockURL: [
    async ({}, use) => {
      const port = await freePort();
      const front = join(desktopDir, "frontend");
      const vite = join(front, "node_modules", "vite", "bin", "vite.js");
      if (!existsSync(vite)) throw new Error("the frontend's packages are missing: npm ci in desktop/frontend");
      const proc: ChildProcess = spawn(process.execPath, [vite, "--mode", "mock", "--host", "127.0.0.1", "--port", String(port), "--strictPort"], {
        cwd: front,
        env: { ...process.env, WAILS_VITE_PORT: String(port) },
        stdio: "ignore",
        windowsHide: true,
      });
      const url = `http://127.0.0.1:${port}/`;
      await until("the mock frontend", async () => (await fetch(url)).ok, 30_000, 200);
      await use(url);
      proc.kill();
    },
    { scope: "worker" },
  ],
});

/** The window's and the sessions' logs in an app's home (logs\desktop). */
function logsOf(a: App): { name: string; text: string }[] {
  const dir = join(a.home.dir, "logs", "desktop");
  if (!existsSync(dir)) return [];
  return readdirSync(dir)
    .filter((f) => statSync(join(dir, f)).isFile())
    .map((f) => ({ name: f, text: readFileSync(join(dir, f), "utf8").slice(-200_000) }));
}
