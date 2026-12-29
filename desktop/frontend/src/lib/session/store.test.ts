import { describe, expect, it } from "vitest";
import { flushSync } from "svelte";
import { mockBackend } from "../backend/mock";
import type { Backend, SessionInfo } from "../contract";
import { Sessions } from "./store.svelte";

/** A backend whose events the test sends itself, in the order the real one
 * may send them (a core stops in the background, after close returned). */
function eventBackend() {
  const listeners = new Map<string, Set<(p: unknown) => void>>();
  const backend = {
    on(name: string, f: (p: unknown) => void) {
      if (!listeners.has(name)) listeners.set(name, new Set());
      listeners.get(name)!.add(f);
      return () => listeners.get(name)?.delete(f);
    },
  } as unknown as Backend;
  const emit = (name: string, payload: unknown) => listeners.get(name)?.forEach((f) => f(payload));
  return { backend, emit };
}

const info = (id: string, more: Partial<SessionInfo> = {}): SessionInfo => ({ id, folder: "D:\\Projects\\Kyro", pid: 7, conversation: "D:\\home\\sessions\\kyro\\2026-12-29T12-45-06.jsonl", state: "ready", started: 1, ...more });

describe("the session store", () => {
  it("applies a core's frames and follows its open prompt", async () => {
    const b = mockBackend({ speed: 0 });
    const sessions = new Sessions(b);
    sessions.listen();
    const info = await b.openSession({ folder: "D:\Projects\poll-app" });
    await new Promise((r) => setTimeout(r, 5));
    const s = sessions.get(info.id)!;
    expect(s.hello?.t).toBe("hello");
    expect(s.t.items[0].kind).toBe("welcome");
    const ack = await s.send({ type: "send_message", text: "picker" });
    expect(ack.status).not.toBe("refused");
    await new Promise((r) => setTimeout(r, 20));
    flushSync();
    expect(s.prompt?.kind).toBe("picker");
    await s.send({ type: "answer", request_id: s.prompt!.id, option_id: "i0" });
    await new Promise((r) => setTimeout(r, 20));
    flushSync();
    expect(s.prompt).toBeUndefined();
    sessions.close();
  });

  it("a closed session never comes back from its last frames or its end (kd-014)", () => {
    const { backend, emit } = eventBackend();
    const sessions = new Sessions(backend);
    sessions.listen();
    emit("kd:session", { session: "s1", what: "started", info: info("s1", { state: "starting" }) });
    emit("kd:frame", { session: "s1", frame: { t: "hello", v: 1 } });
    emit("kd:session", { session: "s2", what: "started", info: info("s2", { state: "starting", conversation: "" }) });
    sessions.activeId = "s1";
    expect(sessions.list.map((s) => s.id)).toEqual(["s1", "s2"]);
    // Close: the window takes it off the list as CloseSession returns ...
    sessions.forget("s1");
    expect(sessions.list.map((s) => s.id)).toEqual(["s2"]);
    expect(sessions.activeId).toBe("s2");
    // ... then its core's last frames, its bye and its end come.
    emit("kd:frame", { session: "s1", frame: { t: "events", events: [{ type: "state", status: { state: "idle" } }] } });
    emit("kd:frame", { session: "s1", frame: { t: "bye" } });
    emit("kd:session", { session: "s1", what: "ended", info: info("s1", { state: "ended", why: "closed" }) });
    expect(sessions.get("s1")).toBeUndefined();
    expect(sessions.list.map((s) => s.id)).toEqual(["s2"]);
    sessions.close();
  });

  it("an end or a bye of a session never seen adds nothing; a first frame still makes one", () => {
    const { backend, emit } = eventBackend();
    const sessions = new Sessions(backend);
    sessions.listen();
    emit("kd:session", { session: "s5", what: "ended", info: info("s5", { state: "ended", why: "idle" }) });
    emit("kd:frame", { session: "s6", frame: { t: "bye" } });
    expect(sessions.list).toEqual([]);
    // a reloaded page: a running session's first frame makes it (CONTRACT 9)
    emit("kd:frame", { session: "s7", frame: { t: "hello", v: 1 } });
    expect(sessions.get("s7")?.hello?.t).toBe("hello");
    // and a session's end it has stays on the list (an end not asked for is shown)
    emit("kd:session", { session: "s7", what: "ended", info: info("s7", { state: "ended", why: "exit status 1" }) });
    expect(sessions.get("s7")?.info.state).toBe("ended");
    sessions.close();
  });
});
