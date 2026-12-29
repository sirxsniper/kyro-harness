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
  /** A pattern on the newest user message: the user's words, without the notes Kyro adds after them (`any` sees those). */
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
  /** The newest user message's words, as the user wrote them. */
  user?: string;
  /** The notes Kyro added after them (today's date, what memory knows …), in their <system-reminder> blocks. */
  notes?: string;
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
    // A port fetch() refuses ("bad port": 6000, 6665-6669, 10080 …, which a
    // low dynamic port range can give) would leave the test unable to reach
    // it: start again on another.
    for (let i = 0; ; i++) {
      const f = await FakeModel.startOnce();
      if (!fetchRefuses(Number(new URL(f.url).port)) || i === 4) {
        if (script) await f.setScript(script);
        return f;
      }
      await f.stop();
    }
  }

  private static async startOnce(): Promise<FakeModel> {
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
    return new FakeModel(url, proc);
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

/** The ports fetch() never connects to (the Fetch standard's bad ports). */
const badPorts = new Set([
  1, 7, 9, 11, 13, 15, 17, 19, 20, 21, 22, 23, 25, 37, 42, 43, 53, 69, 77, 79, 87, 95, 101, 102, 103, 104, 109, 110, 111, 113, 115, 117, 119, 123, 135, 137, 139, 143, 161,
  179, 389, 427, 465, 512, 513, 514, 515, 526, 530, 531, 532, 540, 548, 554, 556, 563, 587, 601, 636, 989, 990, 993, 995, 1719, 1720, 1723, 2049, 3659, 4045, 4190, 5060,
  5061, 6000, 6566, 6665, 6666, 6667, 6668, 6669, 6679, 6697, 10080,
]);

function fetchRefuses(port: number): boolean {
  return badPorts.has(port);
}
