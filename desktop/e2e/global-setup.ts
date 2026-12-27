// Before the E2E run: a run folder for the throwaway homes, the fake model
// server built into it, and the app built when it is missing (or KD_BUILD=1).
// scripts/e2e.ps1 does the building itself and sets KD_RUN_DIR,
// KD_FAKEMODEL and KD_APP_DIR; run alone (npx playwright test), this does it.

import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { appExe, desktopDir, removeDir } from "./lib/env.ts";

function goExe(): string {
  if (process.env.KD_GO) return process.env.KD_GO;
  const sdk = join(process.env.USERPROFILE ?? "", "sdk", "go1.27.5", "go", "bin", "go.exe");
  return existsSync(sdk) ? sdk : "go";
}

const projects = process.argv.filter((a) => a.startsWith("--project=")).map((a) => a.slice("--project=".length));
const onlyMock = projects.length > 0 && projects.every((p) => p === "mock");
// The live suite talks to a real model server: no fake one is built for it.
const onlyLive = projects.length > 0 && projects.every((p) => p === "live");

export default async function globalSetup(): Promise<() => Promise<void>> {
  let made = "";
  if (!process.env.KD_RUN_DIR) {
    made = mkdtempSync(join(tmpdir(), "kd-e2e-"));
    process.env.KD_RUN_DIR = made;
  }
  mkdirSync(process.env.KD_RUN_DIR, { recursive: true });
  if (!onlyMock) {
    if (process.env.KD_BUILD === "1" || !existsSync(appExe())) {
      execFileSync("pwsh", ["-NoProfile", "-File", join(desktopDir, "scripts", "build.ps1"), "-Go", goExe()], { stdio: "inherit", cwd: desktopDir });
    }
    if (!onlyLive && (!process.env.KD_FAKEMODEL || !existsSync(process.env.KD_FAKEMODEL))) {
      const out = join(process.env.KD_RUN_DIR, "fakemodel.exe");
      execFileSync(goExe(), ["build", "-o", out, "./test/fakemodel/cmd/fakemodel"], { stdio: "inherit", cwd: desktopDir });
      process.env.KD_FAKEMODEL = out;
    }
  }
  return async () => {
    if (made && process.env.KD_KEEP !== "1") await removeDir(made);
  };
}
