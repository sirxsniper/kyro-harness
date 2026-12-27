import { describe, expect, it } from "vitest";
import { flushSync } from "svelte";
import { mockBackend } from "../backend/mock";
import { Sessions } from "./store.svelte";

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
});
