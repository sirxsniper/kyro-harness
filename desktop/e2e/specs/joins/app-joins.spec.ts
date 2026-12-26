// The joins between the window, its backend and the session cores, in the
// real app, whatever the frontend draws: two sessions at once, the single
// instance handing a folder over, quitting while Kyro works, a
// conversation reopened, a permission answered, the import offer reading a
// fake Kyro Code folder without changing it, the projects list.

import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { spawnSync } from "node:child_process";
import { join } from "node:path";
import { test, expect } from "../../lib/fixtures.ts";
import { appExe, until } from "../../lib/env.ts";
import { addProject, appEnv } from "../../lib/home.ts";

test("two sessions in two projects work at the same time", async ({ launch }) => {
  const app = await launch({
    folder: false,
    script: {
      models: [{ id: "fake-model", context: 131072 }],
      default: { reply: [{ text: "Slow answer for {{user}}: " }, { long: 60, tps: 40 }] },
    },
  });
  const second = addProject(app.home, "second", { "README.md": "# Second\n" });
  const a = await app.call("OpenSession", { folder: app.home.project });
  const b = await app.call("OpenSession", { folder: second });
  await until("both ready", async () => (await app.sessions()).filter((s) => s.state === "ready").length === 2);
  const [ra, rb] = await Promise.all([app.command(a.id, { type: "send_message", text: "first project" }), app.command(b.id, { type: "send_message", text: "second project" })]);
  expect(ra.what).toBe("started");
  expect(rb.what).toBe("started");
  await app.waitForItem(a.id, (it) => it.kind === "turn_end", "the first turn's end");
  await app.waitForItem(b.id, (it) => it.kind === "turn_end", "the second turn's end");
  const chats = (await app.fake!.chats()).filter((c) => /project$/.test(c.user ?? ""));
  expect(chats).toHaveLength(2);
  // The two replies were being written at the same time.
  const [x, y] = chats.sort((p, q) => p.at - q.at);
  expect(y.at - x.at).toBeLessThan(1000);
  const reply = (await app.transcript(b.id)).items.find((it) => it.kind === "assistant_message");
  expect(reply?.fields.text).toContain("Slow answer for second project");
});

test("a second launch with a folder hands it to the running app and exits", async ({ launch }) => {
  const app = await launch();
  const other = addProject(app.home, "other");
  const t = Date.now();
  const r = spawnSync(appExe(), [other], { env: appEnv(app.home), timeout: 20_000, windowsHide: true });
  expect(r.status).toBe(0);
  expect(Date.now() - t).toBeLessThan(10_000);
  const ev = await app.waitForEvent("kd:open", (d) => typeof d?.folder === "string" && d.folder.toLowerCase() === other.toLowerCase());
  expect(ev).toBeTruthy();
  expect(app.proc.exitCode).toBeNull(); // the first one runs on
});

test("quitting while Kyro works is refused until forced", async ({ launch }) => {
  // Known: the window's api.Event has status as a string (command_ack's),
  // so a state event with the status part does not decode and the window
  // never learns a session works (PLAN.md, Requests from harness).
  test.fail(process.env.KD_STRICT !== "1", "the window never reads a session's status part: Quit(false) quits while Kyro works");
  const app = await launch({
    folder: false,
    script: { models: [{ id: "fake-model", context: 131072 }], default: { reply: [{ text: "Working" }, { wait_ms: 20_000 }, { text: " done" }] } },
  });
  const s = await app.call("OpenSession", { folder: app.home.project });
  await app.waitReady();
  await app.command(s.id, { type: "send_message", text: "work for a while" });
  await until("the session working", async () => (await app.transcript(s.id)).state.status?.state === "working");
  await app.waitForItem(s.id, (it) => it.kind === "assistant_message" && /Working/.test(it.fields.text ?? ""), "the reply begun");
  const q = await app.call("Quit", false);
  expect(q.quitting).toBe(false);
  expect(q.working.map((w: any) => w.id)).toContain(s.id);
  expect(app.proc.exitCode).toBeNull();
  const exited = new Promise<number | null>((r) => app.proc.once("exit", (code) => r(code)));
  await app.call("Quit", true).catch(() => {}); // the window may go before it answers
  const code = await Promise.race([exited, new Promise<string>((r) => setTimeout(() => r("still running"), 15_000))]);
  expect(code).not.toBe("still running");
});

test("a conversation closed and opened again has its history", async ({ launch }) => {
  // Known: the window passes the conversation's path to the core's --resume,
  // which matches ids and names only (PLAN.md, Requests from harness).
  test.fail(process.env.KD_STRICT !== "1", "OpenSession with a conversation's path ends the core: --resume takes no path");
  const app = await launch({
    folder: false,
    script: { models: [{ id: "fake-model", context: 131072 }], default: { reply: [{ text: "Noted: {{user}}" }] } },
  });
  const first = await app.call("OpenSession", { folder: app.home.project });
  await app.waitReady();
  await app.command(first.id, { type: "send_message", text: "remember the word aubergine" });
  await app.waitForItem(first.id, (it) => it.kind === "turn_end", "the turn's end");
  const convs = await until("the conversation listed", async () => {
    const c = await app.call("Conversations", app.home.project);
    return c.find((x: any) => /aubergine/.test(x.title)) ? c : undefined;
  });
  const conv = convs.find((x: any) => /aubergine/.test(x.title));
  expect(conv.turns).toBeGreaterThanOrEqual(1);
  expect((await app.call("CloseSession", first.id, false)).closed).toBe(true);
  await until("the session gone", async () => !(await app.sessions()).some((s) => s.id === first.id));
  const again = await app.call("OpenSession", { folder: app.home.project, conversation: conv.path });
  expect(again.id).not.toBe(first.id);
  let ended = false;
  const back = await until("the history back", async () => {
    ended = ended || !(await app.sessions()).some((s) => s.id === again.id);
    return ended ? { kind: "ended" } : (await app.transcript(again.id)).items.findLast((it) => JSON.stringify(it.fields).includes("aubergine"));
  });
  expect(ended, "the reopened session ended").toBe(false);
  expect(["user_message", "history"]).toContain(back.kind);
});

test("a permission is asked in the window and answered from it", async ({ launch }) => {
  const app = await launch({
    folder: false,
    script: {
      models: [{ id: "fake-model", context: 131072 }],
      turns: [
        { match: { user: "^write" }, reply: [{ tool: "write_file", args: { file_path: "from-window.txt", content: "written\n" } }] },
        { match: { tool: "write_file" }, reply: [{ text: "Wrote it." }] },
      ],
    },
  });
  const s = await app.call("OpenSession", { folder: app.home.project });
  await app.waitReady();
  await app.command(s.id, { type: "send_message", text: "write the file" });
  const p = await app.waitForItem(s.id, (it) => it.kind === "permission" && !it.fields.resolved, "the permission");
  expect(JSON.stringify(p.fields)).toContain("from-window.txt");
  const ack = await app.command(s.id, { type: "answer", request_id: p.id, option_id: "once" });
  expect(ack.status).toBe("accepted");
  await app.waitForItem(s.id, (it) => it.kind === "tool_call" && it.fields.status === "done", "the write done");
  expect(readFileSync(join(app.home.project, "from-window.txt"), "utf8")).toBe("written\n");
});

test("the import offer reads a fake Kyro Code folder and never changes it", async ({ launch }) => {
  const kyroCode = {
    "settings.json": JSON.stringify({ providers: [{ name: "lab", kind: "openai", base_url: "http://127.0.0.1:47999/v1", preset: "custom" }], model: { provider: "lab", model: "m1" } }, null, 2),
    "KYRO.md": "Always answer in short sentences.\n",
    "commands/hello.md": "Say hello.\n",
  };
  const app = await launch({ kyroCode });
  const from = join(app.home.user, ".kyro");
  const before = digest(from);
  const offer = await app.call("ImportOffer");
  expect(offer.available).toBe(true);
  expect(offer.servers.map((s: any) => s.name)).toContain("lab");
  expect(offer.instructions).toBe(true);
  const res = await app.call("Import", { servers: ["lab"], instructions: true, commands: true });
  expect(res.copied.length).toBeGreaterThan(0);
  const settings = JSON.parse(readFileSync(join(app.home.dir, "settings.json"), "utf8"));
  expect(settings.providers.map((p: any) => p.name)).toContain("lab");
  expect(readFileSync(join(app.home.dir, "KYRO.md"), "utf8")).toContain("short sentences");
  expect(digest(from)).toEqual(before);
});

test("the projects list has the open folder and its live session", async ({ launch }) => {
  const app = await launch();
  const [s] = await app.sessions();
  const projects = await until("the project listed", async () => {
    const ps = await app.call("Projects");
    return ps.find((p: any) => p.folder.toLowerCase() === app.home.project.toLowerCase() && (p.live ?? []).includes(s.id)) ? ps : undefined;
  });
  const p = projects.find((x: any) => x.folder.toLowerCase() === app.home.project.toLowerCase());
  expect(p.trusted).toBe(true);
  expect(p.missing).toBeFalsy();
});

/** Every file under a folder with its SHA-256, to see that nothing changed. */
function digest(dir: string): Record<string, string> {
  const out: Record<string, string> = {};
  const walk = (d: string) => {
    if (!existsSync(d)) return;
    for (const f of readdirSync(d)) {
      const p = join(d, f);
      if (statSync(p).isDirectory()) walk(p);
      else out[p.slice(dir.length)] = createHash("sha256").update(readFileSync(p)).digest("hex") + ":" + statSync(p).mtimeMs;
    }
  };
  walk(dir);
  return out;
}

test("the trust question is answered from the window", async ({ launch }) => {
  const app = await launch({ trust: false, folder: false });
  const s = await app.call("OpenSession", { folder: app.home.project });
  await app.waitReady();
  const p = await app.waitForItem(s.id, (it) => it.kind === "picker" && !it.fields.resolved && /trust/i.test(it.fields.title ?? ""), "the trust question");
  const yes = (p.fields.options as any[]).find((o) => /^yes/i.test(o.label));
  await app.command(s.id, { type: "answer", request_id: p.id, option_id: yes.id });
  await app.waitForItem(s.id, (it) => it.kind === "notice" && /Folder trusted/.test(it.fields.text ?? ""), "Folder trusted.");
  expect(readFileSync(join(app.home.dir, "trusted.json"), "utf8").toLowerCase()).toContain(JSON.stringify(app.home.project).slice(1, -1).toLowerCase());
});

test("a setting changed from the window is saved in settings.json", async ({ launch }) => {
  const app = await launch({ folder: false });
  const s = await app.call("OpenSession", { folder: app.home.project });
  await app.waitReady();
  const rows = await app.command(s.id, { type: "desktop.settings" });
  const all = rows.result.groups.flatMap((g: any) => g.rows);
  expect(all.find((r: any) => r.key === "format")?.value).toBe("off");
  const opened = await app.command(s.id, { type: "desktop.setting", name: "format" });
  expect(opened.status).toBe("prompt");
  const p = await app.waitForItem(s.id, (it) => it.id === opened.prompt_id, "the row's picker");
  const on = (p.fields.options as any[]).find((o) => /^on/i.test(o.label));
  expect(on, JSON.stringify(p.fields.options)).toBeTruthy();
  await app.command(s.id, { type: "answer", request_id: p.id, option_id: on.id });
  await until("settings.json saved", () => JSON.parse(readFileSync(join(app.home.dir, "settings.json"), "utf8")).format_after_edit === true);
});

test("the window's place is kept after a restart", async ({ launch }) => {
  const first = await launch({ folder: false });
  const w = await first.call("Window", "maximise");
  await until("maximised", async () => (await first.call("Boot")).window?.maximised === true || w?.maximised === true, 10_000);
  await first.quit({ keep: true });
  const again = await launch({ home: first.home, folder: false, noServer: true });
  const boot = await again.call("Boot");
  expect(boot.window.maximised).toBe(true);
  const prefs = JSON.parse(readFileSync(join(first.home.dir, "desktop", "prefs.json"), "utf8"));
  expect(prefs.window?.maximised).toBe(true);
});

test("the changes view lists what a turn changed", async ({ launch }) => {
  const app = await launch({
    folder: false,
    git: true,
    files: { "README.md": "# Project\n" },
    script: {
      models: [{ id: "fake-model", context: 131072 }],
      turns: [
        { match: { user: "^write" }, reply: [{ tool: "write_file", args: { file_path: "notes.txt", content: "one\ntwo\n" } }] },
        { match: { tool: "write_file" }, reply: [{ text: "Wrote notes.txt." }] },
      ],
    },
  });
  const s = await app.call("OpenSession", { folder: app.home.project, mode: "auto" });
  await app.waitReady();
  await app.command(s.id, { type: "send_message", text: "write the notes" });
  await app.waitForItem(s.id, (it) => it.kind === "turn_end", "the turn's end");
  const ch = await app.command(s.id, { type: "desktop.changes", args: "turn" });
  const f = ch.result.files.find((x: any) => x.path.endsWith("notes.txt"));
  expect(f, JSON.stringify(ch.result)).toBeTruthy();
  expect(f.added).toBe(2);
  const part = (await app.transcript(s.id)).state.desktop;
  expect(part.changed[0].path).toContain("notes.txt");
});
