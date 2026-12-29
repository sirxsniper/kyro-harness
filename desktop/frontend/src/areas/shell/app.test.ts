import { describe, expect, it } from "vitest";
import { mockBackend } from "../../lib/backend/mock";
import type { OpenSessionRequest, SessionInfo } from "../../lib/contract";
import { Session } from "../../lib/session/store.svelte";
import { App } from "./app.svelte";

/** An app on the mock backend that records what openSession was asked. */
function app() {
  const b = mockBackend({ speed: 0 });
  const asked: OpenSessionRequest[] = [];
  const open = b.openSession.bind(b);
  b.openSession = (req) => {
    asked.push(req);
    return open(req);
  };
  const a = new App(b);
  a.sessions.listen();
  return { a, b, asked };
}

function ended(a: App, id: string, more: Partial<SessionInfo>): Session {
  const s = new Session(a.backend, { id, folder: "D:\\Projects\\Kyro", pid: 0, conversation: "", state: "ended", started: 1, ...more });
  a.sessions.list.push(s);
  return s;
}

describe("an ended session opened again (kd-014)", () => {
  it("opens its conversation in a new session, which takes its place", async () => {
    const { a, asked } = app();
    const conv = "C:\\home\\sessions\\kyro\\2026-12-29T12-45-06.jsonl";
    const s = ended(a, "s90", { conversation: conv, why: "idle" });
    a.sessions.activeId = s.id;
    await a.reopen(s);
    expect(asked).toEqual([{ folder: "D:\\Projects\\Kyro", conversation: conv }]);
    expect(a.sessions.get("s90")).toBeUndefined();
    expect(a.sessions.activeId).toBeDefined();
    expect(a.sessions.activeId).not.toBe("s90");
    expect(a.sessions.active?.info.state).not.toBe("ended");
    a.close();
  });

  it("opens it once for a double-click (two clicks before the first has opened it)", async () => {
    const { a, asked } = app();
    const conv = "C:\\home\\sessions\\kyro\\2026-12-29T12-45-06.jsonl";
    const s = ended(a, "s92", { conversation: conv, why: "idle" });
    await Promise.all([a.reopen(s), a.reopen(s)]);
    expect(asked).toEqual([{ folder: "D:\\Projects\\Kyro", conversation: conv }]);
    a.close();
  });

  it("with no conversation known, starts a new session in its folder, never another one's newest (-c)", async () => {
    const { a, asked } = app();
    const s = ended(a, "s91", { conversation: "" });
    a.sessions.activeId = s.id;
    await a.reopen(s);
    expect(asked).toEqual([{ folder: "D:\\Projects\\Kyro" }]);
    expect(asked.some((r) => r.conversation === "continue")).toBe(false);
    expect(a.sessions.get("s91")).toBeUndefined();
    a.close();
  });
});

describe("the window's start with On start: Reopen (kd-014)", () => {
  it("goes on with the last project's conversation though Boot's list has not read it yet", async () => {
    const { a, asked } = app();
    // Boot's projects never wait on the logs: the conversation left at the
    // last quit (written to as it closed) is not in recent yet.
    a.projects = [{ folder: "D:\\Projects\\Kyro", name: "Kyro", pinned: false, lastOpened: 2, missing: false, trusted: true, live: [], recent: [] }];
    await (a as unknown as { startUp(how: string): Promise<void> }).startUp("reopen");
    expect(asked).toEqual([{ folder: "D:\\Projects\\Kyro", conversation: "continue" }]);
    // "continue" is no saved conversation the rail lists as opened
    expect(Object.values(a.openedFrom)).toEqual([]);
    a.close();
  });

  it("starts a new session there with On start: New session", async () => {
    const { a, asked } = app();
    a.projects = [{ folder: "D:\\Projects\\Kyro", name: "Kyro", pinned: false, lastOpened: 2, missing: false, trusted: true, live: [], recent: [] }];
    await (a as unknown as { startUp(how: string): Promise<void> }).startUp("new");
    expect(asked).toEqual([{ folder: "D:\\Projects\\Kyro" }]);
    a.close();
  });
});

describe("the session Settings works through (kd-014 review)", () => {
  function live(a: App, id: string, folder: string): Session {
    const s = new Session(a.backend, { id, folder, pid: 1, conversation: "", state: "ready", started: 2 });
    a.sessions.list.push(s);
    return s;
  }

  it("is never one of another project while a project's ended session is on screen", () => {
    const { a } = app();
    const gone = ended(a, "s80", { folder: "D:\\Projects\\A" });
    const b = live(a, "s81", "D:\\Projects\\B");
    a.sessions.activeId = gone.id;
    // only B runs: Settings offers to start one in A, never reads or writes B's files as "this project"
    expect(a.settingsSession).toBe(gone);
    // another session of A runs: that one
    const a2 = live(a, "s82", "d:\\projects\\a");
    expect(a.settingsSession).toBe(a2);
    // the one on screen while it runs
    a.sessions.activeId = b.id;
    expect(a.settingsSession).toBe(b);
    a.close();
  });

  it("with nothing on screen, is one of the newest project first, else any that runs", () => {
    const { a } = app();
    a.projects = [{ folder: "D:\\Projects\\A", name: "A", pinned: false, lastOpened: 2, missing: false, trusted: true, live: [], recent: [] }];
    const b = live(a, "s83", "D:\\Projects\\B");
    a.sessions.activeId = undefined;
    expect(a.settingsSession).toBe(b);
    const a1 = live(a, "s84", "D:\\Projects\\A");
    expect(a.settingsSession).toBe(a1);
    a.close();
  });
});

describe("a crashed session opened again (kd-014 review)", () => {
  it("takes its crash toast with it, so its Open never shows a session that is gone", async () => {
    const { a } = app();
    const conv = "C:\\home\\sessions\\kyro\\2026-12-29T12-45-06.jsonl";
    const s = ended(a, "s95", { conversation: conv, why: "crash" });
    a.toast({ level: "error", title: "The session ended", body: "it stopped unexpectedly", session: s.id, action: { label: "Open", run: () => a.show(s.id) } });
    const other = a.toast({ level: "error", title: "Another", session: "s96" });
    a.sessions.activeId = s.id;
    await a.reopen(s);
    expect(a.toasts.map((t) => t.title)).toEqual(["Another"]);
    expect(a.toasts[0].id).toBe(other);
    expect(a.sessions.active?.info.state).not.toBe("ended");
    a.close();
  });
});
