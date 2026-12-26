// Kyro Desktop's E2E tests (docs/desktop/TESTING.md):
//   app      the real window over CDP: specs/**/app-*.spec.ts (scripts/e2e.ps1)
//   mock     the frontend with its mock backend in the installed Edge: specs/**/mock-*.spec.ts
//   measure  the resource probe: specs/**/*.measure.ts (scripts/measure.ps1)
//   live     the real window against a real model server: specs/live/live-*.spec.ts
//            (scripts/live.ps1 -Model <id>; skipped without KD_LIVE_MODEL)
// No browser is downloaded: the app's own WebView2 and the installed Edge are used.

import { defineConfig } from "@playwright/test";
import { join } from "node:path";

const run = process.env.KD_RUN_DIR;

export default defineConfig({
  testDir: "./specs",
  outputDir: run ? join(run, "results") : "./test-results",
  globalSetup: "./global-setup.ts",
  reporter: [["list"]],
  timeout: 120_000,
  expect: { timeout: 15_000 },
  workers: 1,
  fullyParallel: false,
  retries: 0,
  projects: [
    { name: "app", testMatch: /app-[^/\\]*\.spec\.ts$/ },
    { name: "mock", testMatch: /mock-[^/\\]*\.spec\.ts$/, use: { channel: "msedge", headless: true, viewport: { width: 1440, height: 920 } } },
    { name: "measure", testMatch: /[^/\\]*\.measure\.ts$/, timeout: 20 * 60_000 },
    { name: "live", testMatch: /live-[^/\\]*\.spec\.ts$/, timeout: 30 * 60_000, expect: { timeout: 30_000 } },
  ],
});
