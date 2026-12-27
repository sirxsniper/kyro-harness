import { describe, expect, it } from "vitest";
import type { CommandAckEvent, CoreFrame, DesktopResults } from "../../contract";
import { mockBackend } from "./index";

describe("the mock's setup", () => {
  it("asks before it installs, as the core's program does", async () => {
    const b = mockBackend({ speed: 0 });
    const first = await b.plugin({ action: "add", source: "https://github.com/me/git-tools.git" });
    expect(first.done).toBe(false);
    expect(first.ask?.options.at(-1)).toBe("No");
    const again = await b.plugin({ action: "add", source: "https://github.com/me/git-tools.git", yes: true });
    expect(again.done).toBe(true);
    expect(again.reload).toBe(true);
  });

  it("offers a written key as ${NAME}", async () => {
    const b = mockBackend({ speed: 0 });
    const r = await b.mcpServer({ action: "add", name: "docs", command: "npx", args: ["-y", "docs"], env: { DOCS_API_KEY: "sk-1" } });
    expect(r.ask?.options).toHaveLength(3);
    const tried = await b.mcpServer({ action: "doctor" });
    expect(tried.servers?.map((s) => s.state)).toEqual(["connected", "failed", "off"]);
  });

  it("refuses a port that is no port", async () => {
    const b = mockBackend({ speed: 0 });
    await expect(b.setReservedPorts(["8080", "nine"])).rejects.toThrow(/not a port/);
    expect(await b.setReservedPorts(["8080", " 8090 - 8092 "])).toEqual(["8080", "8090-8092"]);
  });

  it("answers desktop.extensions and desktop.memory in a session", async () => {
    const b = mockBackend({ speed: 0 });
    const acks: CommandAckEvent[] = [];
    b.on("kd:frame", (e) => {
      const f = e.frame as CoreFrame;
      if (f.t === "events") for (const ev of f.events) if (ev.type === "command_ack") acks.push(ev);
    });
    const s = await b.openSession({ folder: "D:\\Projects\\kyro-console" });
    await new Promise((r) => setTimeout(r, 5));
    await b.command(s.id, { type: "desktop.extensions", id: "x1" });
    await b.command(s.id, { type: "desktop.memory", id: "x2", args: "add", value: { text: "Port 8123 for the dev server." } });
    await new Promise((r) => setTimeout(r, 5));
    const ext = acks.find((a) => a.command_id === "x1")?.result as DesktopResults["desktop.extensions"];
    expect(ext.mcp.length).toBeGreaterThan(0);
    expect(ext.plugins.some((p) => p.state === "replaced")).toBe(true);
    const mem = acks.find((a) => a.command_id === "x2")?.result as DesktopResults["desktop.memory"];
    expect(mem.memory[0].text).toBe("Port 8123 for the dev server.");
  });
});
