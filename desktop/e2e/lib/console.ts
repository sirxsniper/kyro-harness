// A real Kyro console on this computer, for the remote-control viewer spec:
// the console of the kyro-console checkout $KD_CONSOLE_DIR, run by
// lib/console_up.py as its own tests run it (its stdlib fake engine, a
// throwaway data folder, free ports, no public host) with three test
// accounts made there, each with two-step sign-in on. Never the owner's
// console, never a real account: the passwords and TOTP secrets are made
// for the run and kept in its throwaway folder. Ends when stop() closes
// its stdin (or when the runner dies).

import { spawn, type ChildProcess } from "node:child_process";
import { createHmac } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import type { BrowserContext, Page } from "playwright-core";
import { freePort, scratch, until } from "./env.ts";

export interface Account {
  id: number;
  username: string;
  password: string;
  totp_hex: string;
  display: string;
}

/** The kyro-console checkout the spec runs ($KD_CONSOLE_DIR), or "" when there is none. */
export function consoleDir(): string {
  const d = process.env.KD_CONSOLE_DIR ?? "";
  return d && existsSync(join(d, "kyro_console", "app.py")) && existsSync(join(d, "tests", "conftest.py")) ? d : "";
}

export class LocalConsole {
  readonly base: string;
  readonly accounts: Record<string, Account>;
  private proc: ChildProcess;
  private used = new Map<string, number>();

  private constructor(base: string, accounts: Record<string, Account>, proc: ChildProcess) {
    this.base = base;
    this.accounts = accounts;
    this.proc = proc;
  }

  /** Starts it on free ports; its accounts are boss (owner), tester and other. */
  static async start(): Promise<LocalConsole> {
    const dir = consoleDir();
    if (!dir) throw new Error("KD_CONSOLE_DIR is not a kyro-console checkout");
    const data = scratch("console-");
    const creds = join(data, "creds.json");
    const [port, tunnel] = [await freePort(), await freePort()];
    const script = join(dirname(fileURLToPath(import.meta.url)), "console_up.py");
    const proc = spawn(process.env.KD_CONSOLE_PYTHON || "python", ["-B", script, dir, join(data, "console"), creds, String(port), String(tunnel)], {
      cwd: data,
      env: { ...process.env, PYTHONDONTWRITEBYTECODE: "1" },
      stdio: ["pipe", "pipe", "pipe"],
      windowsHide: true,
    });
    let out = "";
    proc.stdout?.on("data", (b) => (out += String(b)));
    proc.stderr?.on("data", (b) => (out = (out + String(b)).slice(-8000)));
    await until("the local console", () => {
      if (proc.exitCode !== null) throw new Error(`the local console ended (${proc.exitCode}):\n${out}`);
      return out.includes("ready") && existsSync(creds);
    }, 60_000, 100);
    const c = JSON.parse(readFileSync(creds, "utf8"));
    return new LocalConsole(c.base, c.accounts, proc);
  }

  /** A TOTP code of the account for a step not used yet (the console takes each step once), waiting for the next step when all three are used. */
  async code(who: string): Promise<string> {
    const a = this.accounts[who];
    for (;;) {
      const now = Math.floor(Date.now() / 30_000);
      const last = this.used.get(who) ?? 0;
      for (const s of [now - 1, now, now + 1]) {
        if (s > last) {
          this.used.set(who, s);
          return hotp(a.totp_hex, s);
        }
      }
      await new Promise((r) => setTimeout(r, 1000));
    }
  }

  /** Signs the account in on the console's own page (password, then a code) in a new page of the context (one signed in already goes on); the page lands on next. */
  async signIn(ctx: BrowserContext, who: string, next = "/chat"): Promise<Page> {
    const a = this.accounts[who];
    const p = await ctx.newPage();
    await p.goto(this.base + "/signin?next=" + encodeURIComponent(next));
    if (!p.url().includes("/signin")) return p; // the context is signed in already
    await p.locator("#f1").fill(a.username);
    await p.locator("#f2").fill(a.password);
    await p.getByRole("button", { name: "Continue" }).click();
    const box = p.locator('input[autocomplete="one-time-code"]').first();
    await box.click();
    await p.keyboard.type(await this.code(who));
    await p.waitForURL((u) => !String(u).includes("/signin"), { timeout: 20_000 });
    return p;
  }

  /** Approves a device sign-in code on the console's device page as the account signed in on page p (the step-up asks a new code). */
  async approve(p: Page, who: string, userCode: string): Promise<void> {
    await p.goto(this.base + "/device?code=" + encodeURIComponent(userCode));
    await p.getByRole("button", { name: "Approve" }).click();
    const step = p.locator("dialog[open]");
    await step.locator("input").first().waitFor();
    await step.locator("input").first().click();
    await p.keyboard.type(await this.code(who));
    const confirm = step.getByRole("button", { name: "Confirm" });
    if (await confirm.isEnabled().catch(() => false)) await confirm.click().catch(() => undefined);
    await p.getByText(/is signed in/).first().waitFor({ timeout: 20_000 });
  }

  async stop(): Promise<void> {
    this.proc.stdin?.end();
    await until("the local console to stop", () => this.proc.exitCode !== null, 30_000, 100).catch(() => this.proc.kill());
  }
}

function hotp(hex: string, counter: number): string {
  const b = Buffer.alloc(8);
  b.writeBigUInt64BE(BigInt(counter));
  const mac = createHmac("sha1", Buffer.from(hex, "hex")).update(b).digest();
  const off = mac[mac.length - 1] & 0x0f;
  return String((mac.readUInt32BE(off) & 0x7fffffff) % 1_000_000).padStart(6, "0");
}
