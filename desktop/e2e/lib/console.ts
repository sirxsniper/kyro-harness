// A real Kyro console on this computer, for the remote-control viewer spec:
// the console of the kyro-console checkout $KD_CONSOLE_DIR, run by
// lib/console_up.py as its own tests run it (its stdlib fake engine, a
// throwaway data folder, free ports, no public host) with three test
// accounts made there, each with two-step sign-in on. Never the owner's
// console, never a real account: the passwords and TOTP secrets are made
// for the run and kept in its throwaway folder. Ends when stop() closes
// its stdin (or when the runner dies).
//
// With { fakeCloud: true } the console has Kyro Cloud, the checkout's
// tests/fake_cloud.py standing in for the service with a throwaway key;
// its stdin commands (console_up.py) switch it per account or for all
// (setCloud), approve a device code, count the cloud rows and the key's
// leaks, and list what reached the fake service.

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
  /** The fake Kyro Cloud service's address, when it has one. */
  readonly cloud?: { url: string };
  private proc: ChildProcess;
  private used = new Map<string, number>();
  private lines: string[];
  private waiting: ((line: string) => void)[] = [];
  private asking: Promise<unknown> = Promise.resolve();

  private constructor(base: string, accounts: Record<string, Account>, proc: ChildProcess, lines: string[], cloud?: { url: string }) {
    this.base = base;
    this.accounts = accounts;
    this.proc = proc;
    this.lines = lines;
    this.cloud = cloud;
  }

  /** Starts it on free ports; its accounts are boss (owner), tester and other. fakeCloud: Kyro Cloud on a fake service. */
  static async start(o: { fakeCloud?: boolean } = {}): Promise<LocalConsole> {
    const dir = consoleDir();
    if (!dir) throw new Error("KD_CONSOLE_DIR is not a kyro-console checkout");
    const data = scratch("console-");
    const creds = join(data, "creds.json");
    const [port, tunnel] = [await freePort(), await freePort()];
    const script = join(dirname(fileURLToPath(import.meta.url)), "console_up.py");
    const env: NodeJS.ProcessEnv = { ...process.env, PYTHONDONTWRITEBYTECODE: "1" };
    if (o.fakeCloud) env.KD_FAKE_CLOUD = "1";
    const proc = spawn(process.env.KD_CONSOLE_PYTHON || "python", ["-B", script, dir, join(data, "console"), creds, String(port), String(tunnel)], {
      cwd: data,
      env,
      stdio: ["pipe", "pipe", "pipe"],
      windowsHide: true,
    });
    let out = "";
    let part = "";
    const lines: string[] = [];
    let me: LocalConsole | undefined;
    proc.stdout?.on("data", (b) => {
      out += String(b);
      part += String(b);
      const all = part.split(/\r?\n/);
      part = all.pop() ?? "";
      for (const l of all) {
        if (!/^(ok|error)\b/.test(l)) continue;
        const w = me?.waiting.shift();
        if (w) w(l);
        else lines.push(l);
      }
    });
    proc.stderr?.on("data", (b) => (out = (out + String(b)).slice(-8000)));
    await until("the local console", () => {
      if (proc.exitCode !== null) throw new Error(`the local console ended (${proc.exitCode}):\n${out}`);
      return out.includes("ready") && existsSync(creds);
    }, 60_000, 100);
    const c = JSON.parse(readFileSync(creds, "utf8"));
    me = new LocalConsole(c.base, c.accounts, proc, lines, c.cloud);
    return me;
  }

  /** One command on its stdin (console_up.py); its answer, after "ok" (an "error …" throws). */
  async ask(cmd: string): Promise<string> {
    const run = this.asking.then(
      () =>
        new Promise<string>((resolve, reject) => {
          const t = setTimeout(() => reject(new Error(`the local console did not answer "${cmd}"`)), 30_000);
          const take = (l: string) => (clearTimeout(t), l.startsWith("ok") ? resolve(l.slice(2).trim()) : reject(new Error(l)));
          const early = this.lines.shift();
          if (early) take(early);
          else this.waiting.push(take);
          this.proc.stdin?.write(cmd + "\n");
        }),
    );
    this.asking = run.catch(() => undefined);
    return run;
  }

  /** Kyro Cloud on or off for an account ("tester"), or for everyone ("all"). */
  async setCloud(who: string, on: boolean): Promise<void> {
    await this.ask(`cloud ${who} ${on ? "on" : "off"}`);
  }

  /** Approves a device sign-in code as the account, with no browser (the console's own decide). */
  async approveCode(who: string, userCode: string): Promise<void> {
    await this.ask(`approve ${who} ${userCode}`);
  }

  /** The cloud rows the console wrote, by api ({cloud_chat: 2, cloud_image: 1, …}). */
  async cloudRows(): Promise<Record<string, number>> {
    return JSON.parse(await this.ask("requests"));
  }

  /** How many times the fake service's key is in the console's logs, rows and audit. */
  async keyLeaks(): Promise<number> {
    return Number(await this.ask("leaks"));
  }

  /** What reached the fake service (method, path, multipart part names). */
  async fakeRequests(): Promise<{ method: string; path: string; parts: string[] }[]> {
    return JSON.parse(await this.ask("fake"));
  }

  /** The files remote control uploaded to the console, by remote. */
  async remoteBlobs(): Promise<{ remote: string; blob: string; content_type: string; size: number }[]> {
    return JSON.parse(await this.ask("blobs"));
  }

  async fakeReset(): Promise<void> {
    await this.ask("fake reset");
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
    // The fields by their labels: their ids are a count the page keeps (K.field's "f" + n), so a field made
    // before the form (a view drawn first while the page starts) moves them by one, and "#f1"/"#f2" put the
    // password in the username box (the fix round's whole run: "Enter your username or email and your
    // password." under a username box holding the password, then 8 minutes waiting for the code box).
    const user = p.getByLabel("Username or email", { exact: true });
    const pass = p.getByLabel("Password", { exact: true });
    const box = p.locator('input[autocomplete="one-time-code"]').first();
    for (let tries = 1; ; tries++) {
      await user.fill(a.username);
      await pass.fill(a.password);
      // the form drawn again while it was filled leaves it empty: filled again (never a wrong password sent)
      if ((await user.inputValue()) === a.username && (await pass.inputValue()) === a.password) {
        await p.getByRole("button", { name: "Continue" }).click();
        if (await box.waitFor({ timeout: 15_000 }).then(() => true, () => false)) break;
      }
      if (tries === 3 || !(await user.isVisible())) {
        const said = await p.getByRole("alert").first().innerText().catch(() => "");
        throw new Error(`the console's sign-in did not take ${who}'s password after ${tries} tries${said ? ` (it said: ${said})` : ""}`);
      }
    }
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
