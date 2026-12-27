// Where things are and small helpers shared by the E2E library.

import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export const e2eDir = resolve(dirname(fileURLToPath(import.meta.url)), "..");
export const desktopDir = resolve(e2eDir, "..");
export const repoDir = resolve(desktopDir, "..");

/** Ports the owner's own servers use: never listened on, never given out. */
export const reservedPorts = new Set([8080, 8090, 8091, 8092, 8888, 18080]);

/** The folder the built app is in: $KD_APP_DIR, else desktop/bin. */
export function appDir(): string {
  return process.env.KD_APP_DIR || join(desktopDir, "bin");
}

/** The window's program file. */
export function appExe(): string {
  return process.env.KD_APP_EXE || join(appDir(), "kyro-desktop.exe");
}

/** The fake model server's program ($KD_FAKEMODEL, made by global setup). */
export function fakeModelExe(): string {
  const p = process.env.KD_FAKEMODEL;
  if (!p || !existsSync(p)) throw new Error("KD_FAKEMODEL is not set: run through scripts/e2e.ps1 or the Playwright config's global setup");
  return p;
}

/** The folder this run keeps its throwaway homes, screenshots and reports in. */
export function runDir(): string {
  return process.env.KD_RUN_DIR || join(tmpdir(), "kd-e2e");
}

/** A new throwaway folder in the run's folder. */
export function scratch(prefix: string): string {
  return mkdtempSync(join(runDir(), prefix));
}

/** A free TCP port on 127.0.0.1, never a reserved one. */
export async function freePort(): Promise<number> {
  for (let i = 0; i < 20; i++) {
    const port = await new Promise<number>((res, rej) => {
      const s = createServer();
      s.once("error", rej);
      s.listen(0, "127.0.0.1", () => {
        const a = s.address();
        const p = typeof a === "object" && a ? a.port : 0;
        s.close(() => res(p));
      });
    });
    if (port > 1024 && !reservedPorts.has(port)) return port;
  }
  throw new Error("no free port");
}

export const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/** Removes a folder, trying again while Windows still holds a file in it. */
export async function removeDir(dir: string): Promise<void> {
  for (let i = 0; i < 40; i++) {
    try {
      rmSync(dir, { recursive: true, force: true });
      return;
    } catch {
      await sleep(250);
    }
  }
  rmSync(dir, { recursive: true, force: true, maxRetries: 5 });
}

/** Waits until f returns something truthy (polling), or throws after ms. */
export async function until<T>(what: string, f: () => Promise<T | undefined | null | false> | T | undefined | null | false, ms = 30_000, every = 100): Promise<T> {
  const end = Date.now() + ms;
  let last: unknown;
  for (;;) {
    try {
      const v = await f();
      if (v) return v as T;
    } catch (e) {
      last = e;
    }
    if (Date.now() > end) throw new Error(`waited ${ms} ms for ${what}${last ? ` (${String(last)})` : ""}`);
    await sleep(every);
  }
}
