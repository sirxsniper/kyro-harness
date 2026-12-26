// The fake model server (desktop/test/fakemodel) as a child process: its
// address, its script (replaced at any time) and the requests it got.

import { spawn, type ChildProcess } from "node:child_process";
import { readFileSync } from "node:fs";
import { createInterface } from "node:readline";
import { fakeModelExe } from "./env.ts";

/** A script for the fake server (see docs/desktop/TESTING.md, "Scripts"). */
export interface Script {
  models?: Model[];
  turns?: Turn[];
  default?: Turn;
  tps?: number;
  chunk?: number;
}
export interface Model {
  id: string;
  context?: number;
  max_output?: number;
  no_tools?: boolean;
  reject_tools?: boolean;
  vision?: boolean;
  accept_images?: boolean;
  reasoning?: boolean;
  think_tags?: boolean;
  no_reasoning?: boolean;
  efforts?: string[];
  loaded?: boolean;
  owned_by?: string;
}
export interface Match {
  user?: string;
  tool_result?: string;
  tool?: string;
  after?: "user" | "tool";
  system?: string;
  not_system?: string;
  any?: string;
  model?: string;
  tools?: boolean;
  images?: boolean;
  api?: "openai" | "anthropic";
}
export interface Step {
  error?: { status?: number; message?: string; type?: string; code?: string; retry_after?: number; headers?: Record<string, string> };
  drop?: boolean;
  hang?: boolean;
  wait_ms?: number;
  ping?: boolean;
  reasoning?: string;
  long_reasoning?: number;
  text?: string;
  long?: number;
  tool?: string;
  args?: unknown;
  id?: string;
  tps?: number;
  chunk?: number;
}
export interface Turn {
  name?: string;
  match?: Match;
  times?: number;
  reply?: Step[];
  finish?: string;
  usage?: { prompt?: number; completion?: number; cached?: number };
  headers?: Record<string, string>;
  tps?: number;
  chunk?: number;
}
/** One request the fake server got (it never holds a key). */
export interface FakeRequest {
  n: number;
  at: number;
  api: string;
  method: string;
  path: string;
  model?: string;
  stream?: boolean;
  tools?: string[];
  system?: string;
  messages?: number;
  last_role?: string;
  user?: string;
  tool_result?: string;
  tool_name?: string;
  images?: number;
  images_last?: number;
  turn?: string;
  status: number;
  outcome?: string;
  user_agent?: string;
  has_key?: boolean;
  size: number;
}

export class FakeModel {
  readonly url: string;
  private proc: ChildProcess;

  private constructor(url: string, proc: ChildProcess) {
    this.url = url;
    this.proc = proc;
  }

  /** Starts the server with a script (an object or a file); its first line is its address. */
  static async start(script?: Script | string): Promise<FakeModel> {
    const args = ["-addr", "127.0.0.1:0"];
    const proc = spawn(fakeModelExe(), args, { stdio: ["pipe", "pipe", "pipe"], windowsHide: true });
    const rl = createInterface({ input: proc.stdout! });
    const url = await new Promise<string>((res, rej) => {
      const t = setTimeout(() => rej(new Error("the fake model server did not start")), 15_000);
      rl.once("line", (l) => {
        clearTimeout(t);
        res(l.trim());
      });
      proc.once("exit", (code) => rej(new Error(`the fake model server ended (${code})`)));
    });
    rl.close();
    const f = new FakeModel(url, proc);
    if (script) await f.setScript(script);
    return f;
  }

  /** The server's root (http://127.0.0.1:<port>). */
  get origin(): string {
    return this.url.replace(/\/v1$/, "");
  }

  /** Replaces the script; every turn's count starts again. */
  async setScript(script: Script | string): Promise<void> {
    const body = typeof script === "string" ? readFileSync(script, "utf8") : JSON.stringify(script);
    const r = await fetch(this.origin + "/_fake/script", { method: "PUT", body });
    if (!r.ok) throw new Error("the fake server refused the script: " + (await r.text()));
  }

  /** The requests so far (after number since). */
  async requests(since = 0): Promise<FakeRequest[]> {
    const r = await fetch(`${this.origin}/_fake/requests?since=${since}`);
    return (await r.json()) as FakeRequest[];
  }

  /** The chat requests so far (model lists left out). */
  async chats(): Promise<FakeRequest[]> {
    return (await this.requests()).filter((r) => r.path.endsWith("/chat/completions") || r.path.endsWith("/messages"));
  }

  async reset(): Promise<void> {
    await fetch(this.origin + "/_fake/reset", { method: "POST" });
  }

  /** Stops the server (its standard input closing ends it). */
  async stop(): Promise<void> {
    if (this.proc.exitCode !== null) return;
    const done = new Promise<void>((r) => this.proc.once("exit", () => r()));
    this.proc.stdin?.end();
    const t = setTimeout(() => this.proc.kill(), 5000);
    await done;
    clearTimeout(t);
  }
}
