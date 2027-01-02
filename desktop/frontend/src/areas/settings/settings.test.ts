// The settings area's own logic: keys as the table writes and shows them,
// the engine's prompt texts read, the QR code's structure and its error
// correction, and the engine link's flows against the mock core.

import { describe, expect, it } from "vitest";
import { mockBackend } from "../../lib/backend/mock";
import { Sessions } from "../../lib/session/store.svelte";
import { mockEngine } from "./dev/mockEngine";
import { mul, qr, rsDivisor, rsRemainder } from "./dialogs/qr";
import { EngineLink, findOption, settingsPrompts } from "./engine.svelte";
import { readMcpSignIn, readSignIn, splitTitle, tidy } from "./prompts/text";
import { clashes, comboOf, showKeys } from "./sections/keys";
import { stepOf } from "./firstrun/steps";
import { privacyURL, updateKind, updateLine, updateModes } from "./sections/updates";

const key = (k: string, code: string, mods: Partial<Record<"ctrlKey" | "altKey" | "shiftKey" | "metaKey", boolean>> = {}) => ({
  key: k,
  code,
  ctrlKey: false,
  altKey: false,
  shiftKey: false,
  metaKey: false,
  ...mods,
});

describe("keys", () => {
  it("writes a press as the table does", () => {
    expect(comboOf(key("K", "KeyK", { ctrlKey: true, shiftKey: true }))).toBe("Ctrl+Shift+K");
    expect(comboOf(key("<", "Comma", { ctrlKey: true, shiftKey: true }))).toBe("Ctrl+Shift+,");
    expect(comboOf(key("!", "Digit1", { ctrlKey: true, shiftKey: true }))).toBe("Ctrl+Shift+1");
    expect(comboOf(key("ArrowUp", "ArrowUp", { altKey: true }))).toBe("Alt+ArrowUp");
    expect(comboOf(key("F2", "F2"))).toBe("F2");
    expect(comboOf(key("Control", "ControlLeft", { ctrlKey: true }))).toBe("");
  });

  it("shows keys as people read them", () => {
    expect(showKeys("Ctrl+Shift+P")).toBe("Ctrl Shift P");
    expect(showKeys("Alt+ArrowUp")).toBe("Alt ↑");
    expect(showKeys("Escape Escape")).toBe("Esc Esc");
  });

  it("names the actions that keys clash with", () => {
    expect(clashes("palette", "Ctrl+N", {})).toEqual(["New session"]);
    // Open a folder is Ctrl Shift O (design spec 8j); Ctrl O is the tool output's alone
    expect(clashes("openFolder", "Ctrl+Shift+O", {})).toEqual([]);
    expect(clashes("openFolder", "Ctrl+O", {})).toEqual(["Tool output"]);
    expect(clashes("palette", "Ctrl+Shift+K", {})).toEqual([]);
    expect(clashes("palette", "Ctrl+Shift+K", { newSession: "Ctrl+Shift+K" })).toEqual(["New session"]);
    // the message box's other keys for a new line count too
    expect(clashes("palette", "Ctrl+J", {})).toEqual(["New line"]);
    expect(clashes("newline", "Ctrl+J", {})).toEqual([]);
  });
});

describe("prompt texts", () => {
  const box =
    "Sign in to your Kyro console\n\n╭────────────────╮\n│  Code     WXYZ-4821  │\n│  Address  https://kyro.skynest.uk/device │\n╰────────────────╯\n\nThe page is open in your browser: check the code matches, then confirm it.\n\n⠙ Waiting for you to confirm · the code works for 9 min";

  it("reads the device-code box", () => {
    const b = readSignIn(box);
    expect(b.code).toBe("WXYZ-4821");
    expect(b.address).toBe("https://kyro.skynest.uk/device");
    expect(b.left).toBe("9 min");
    expect(b.how).toMatch(/^The page is open/);
  });

  it("splits a title into the dialog's title and text", () => {
    expect(splitTitle("Do you trust the files in this folder?\nD:\\x\n\nKyro will read files")).toEqual({
      title: "Do you trust the files in this folder?",
      body: "D:\\x\n\nKyro will read files",
    });
    expect(tidy("│ a │\n\n\n\nb")).toBe("a\n\nb");
  });

  it("finds an option by its label or its start", () => {
    const opts = [
      { id: "i0", label: "Sign in with your Kyro account (recommended)" },
      { id: "i1", label: "Use an API key" },
    ];
    expect(findOption(opts, "Use an API key")?.id).toBe("i1");
    expect(findOption(opts, "Sign in with your Kyro account")?.id).toBe("i0");
    expect(findOption(opts, /^Sign in with/)?.id).toBe("i0");
    expect(findOption(opts, "Stop")).toBeUndefined();
  });

  it("knows the first run's step of each engine prompt", () => {
    const p = (title: string) => ({ id: "p1", kind: "picker" as const, fields: { title, options: [] } });
    expect(stepOf(p("Do you trust the files in this folder?\nD:\\x"))).toBe("project");
    expect(stepOf(p("Welcome to Kyro Desktop. Connect a model server to start."))).toBe("connect");
    expect(stepOf(p(box))).toBe("signin");
    expect(stepOf(p("Choose a model to start."))).toBe("model");
    expect(stepOf(p("How much should Kyro ask you? (Shift+Tab changes it any time)"))).toBe("mode");
    // After the code is confirmed the server is named on the same step, never back on Connect.
    expect(stepOf({ id: "p2", kind: "field" as const, fields: { label: "Signed in as Test User (member), 1 model. Name this server" } as never })).toBe("signin");
  });

  it("reads an MCP server's sign-in box, its address joined back", () => {
    const mcp =
      "Sign in to the MCP server kd-web\n\nThe page is on 127.0.0.1:7441\n\nhttp://127.0.0.1:7441/authorize?c\nlient_id=kd&state=1CF7\n\nOpen the address in a browser and sign in. When that browser is on another\ncomputer its last page does not load: paste that page's address here.\n\n⠙ Waiting for you to sign in";
    const b = readMcpSignIn(mcp);
    expect(b.server).toBe("kd-web");
    expect(b.host).toBe("127.0.0.1:7441");
    expect(b.url).toBe("http://127.0.0.1:7441/authorize?client_id=kd&state=1CF7");
    expect(b.how).toMatch(/^Open the address in a browser and sign in\. When that browser is on another computer/);
    expect(b.note).toBe("");
    expect(readMcpSignIn(mcp.replace("⠙ Waiting", "Copied the address.\n\n⠙ Waiting")).note).toBe("Copied the address.");
  });
});

describe("QR code", () => {
  // The Reed-Solomon codeword's syndromes are zero at α^0 … α^(n-1).
  it("makes error correction a reader can check", () => {
    const data = [...new TextEncoder().encode("https://kyro.skynest.uk/rc/7f3a9c2e41")];
    for (const n of [10, 16, 26]) {
      const word = [...data, ...rsRemainder(data, rsDivisor(n))];
      let a = 1;
      for (let i = 0; i < n; i++) {
        let s = 0;
        for (const c of word) s = mul(s, a) ^ c;
        expect(s).toBe(0);
        a = mul(a, 2);
      }
    }
  });

  it("draws the finders, timing and two equal format copies", () => {
    const m = qr("https://kyro.skynest.uk/rc/7f3a9c2e41");
    const n = m.length;
    expect((n - 17) % 4).toBe(0);
    expect(n).toBe(29); // 38 bytes at M: version 3
    const finder = (x: number, y: number) => {
      for (let dy = 0; dy < 7; dy++)
        for (let dx = 0; dx < 7; dx++) {
          const d = Math.max(Math.abs(dx - 3), Math.abs(dy - 3));
          expect(m[y + dy][x + dx]).toBe(d !== 2);
        }
    };
    finder(0, 0);
    finder(n - 7, 0);
    finder(0, n - 7);
    for (let i = 8; i < n - 8; i++) {
      expect(m[6][i]).toBe(i % 2 === 0);
      expect(m[i][6]).toBe(i % 2 === 0);
    }
    const a: boolean[] = [];
    for (let i = 0; i <= 5; i++) a.push(m[i][8]);
    a.push(m[7][8], m[8][8], m[8][7]);
    for (let i = 9; i < 15; i++) a.push(m[8][14 - i]);
    const b: boolean[] = [];
    for (let i = 0; i < 8; i++) b.push(m[8][n - 1 - i]);
    for (let i = 8; i < 15; i++) b.push(m[n - 15 + i][8]);
    expect(a).toEqual(b);
    // The format word: M (0b00) and a mask, BCH-coded, masked with 0x5412.
    const bits = a.reduce((v, on, i) => v | ((on ? 1 : 0) << i), 0) ^ 0x5412;
    expect(bits >> 13).toBe(0);
    let rem = bits >> 10;
    for (let i = 0; i < 10; i++) rem = (rem << 1) ^ ((rem >>> 9) * 0x537);
    expect(((bits >> 10) << 10) | rem).toBe(bits);
    expect(m[n - 8][8]).toBe(true);
  });
});

describe("the engine link", () => {
  async function setup() {
    const backend = mockBackend({ speed: 0 });
    const sessions = new Sessions(backend);
    sessions.listen();
    const info = await backend.openSession({ folder: "D:\\Projects\\kyro-console" });
    const core = backend.cores.get(info.id)!;
    core.scenarios.unshift(mockEngine(core));
    await new Promise((r) => setTimeout(r, 30));
    const s = sessions.get(info.id)!;
    const engine = new EngineLink();
    engine.start();
    engine.attach(s);
    await engine.refresh();
    return { engine, s };
  }

  it("reads the rows and changes one through its own picker, closing the Settings list it goes back to", async () => {
    const { engine, s } = await setup();
    expect(engine.value("format")).toBe("off");
    const r = await engine.change("format", [{ pick: "On" }]);
    expect(r.ok).toBe(true);
    expect(engine.value("format")).toMatch(/^on/);
    expect(r.said.map((x) => x.text)).toContain("Format after edits: on");
    expect(s.prompt).toBeUndefined();
    const pickers = s.t.items.filter((i) => i.kind === "picker");
    expect(pickers.every((p) => settingsPrompts.has(p.id) && (p.fields as { resolved?: unknown }).resolved)).toBe(true);
    engine.stop();
  });

  it("reads a list and closes it", async () => {
    const { engine, s } = await setup();
    engine.list("trusted");
    for (let i = 0; i < 50 && !engine.lists.trusted; i++) await new Promise((r) => setTimeout(r, 10));
    expect(engine.lists.trusted?.options.map((o) => o.label)).toEqual(["D:\\Projects\\kyro-console", "D:\\Projects\\kyro-harness", "D:\\Projects\\poll-app"]);
    expect(s.prompt).toBeUndefined();
    engine.stop();
  });

  it("hands what only the user can answer to the dialog", async () => {
    const { engine } = await setup();
    const done = engine.change("exa");
    for (let i = 0; i < 50 && !engine.dialog; i++) await new Promise((r) => setTimeout(r, 10));
    expect(engine.dialog?.kind).toBe("field");
    await engine.answer({ text: "exa-key-1234" });
    const r = await done;
    expect(r.ok).toBe(true);
    expect(engine.value("exa")).toBe("key ••••1234");
    engine.stop();
  });

  it("sets the optional SearXNG address beside the Exa key, refusing one that is not http(s), and clears it", async () => {
    const { engine } = await setup();
    expect(engine.value("exa")).toBe("not needed: only the fallback");
    expect(engine.value("searxng")).toBe("none: not needed with a Kyro console");
    let r = await engine.change("searxng", [{ text: "ftp://10.0.0.5" }]);
    expect(r.said.at(-1)?.level).toBe("error");
    expect(engine.value("searxng")).toBe("none: not needed with a Kyro console");
    r = await engine.change("searxng", [{ text: "http://10.0.0.5:8888/" }]);
    expect(r.ok).toBe(true);
    expect(r.said.map((x) => x.text)).toContain("SearXNG address saved: http://10.0.0.5:8888 (searches use it within a minute).");
    expect(engine.value("searxng")).toBe("http://10.0.0.5:8888");
    r = await engine.change("searxng", [{ text: "" }]);
    expect(r.said.map((x) => x.text)).toContain("No SearXNG address: searches go to the Kyro console, then Exa.");
    expect(engine.value("searxng")).toBe("none: not needed with a Kyro console");
    engine.stop();
  });

  it("follows a chain: a server's actions, then its field", async () => {
    const { engine } = await setup();
    const r = await engine.change("servers", [{ pick: "llama.cpp" }, { pick: "Set or change the key" }, { text: "sk-local-9876" }]);
    expect(r.ok).toBe(true);
    expect(r.said.map((x) => x.text)).toContain("Key saved for llama.cpp (applies from the next start).");
    engine.stop();
  });
});

describe("updates", () => {
  it("names the three choices as Kyro Code does", () => {
    expect(updateModes.map((m) => m.value)).toEqual(["notify", "auto", "off"]);
    expect(updateModes.map((m) => m.label)).toEqual(["Tell me", "Install on their own", "Off"]);
  });

  it("knows which builds update themselves", () => {
    expect(updateKind({ portable: false }, { state: "idle" })).toBe("installed");
    expect(updateKind({ portable: false }, undefined)).toBe("installed");
    // a development or isolated build: its updater is off
    expect(updateKind({ portable: false }, { state: "off" })).toBe("build");
    // the portable app never checks, whatever the updater says
    expect(updateKind({ portable: true }, { state: "off" })).toBe("portable");
    expect(updateKind({ portable: true }, { state: "idle" })).toBe("portable");
  });

  it("says what each choice does", () => {
    expect(updateLine("notify")).toMatch(/every 2 hours, and tells you here/);
    expect(updateLine("auto")).toMatch(/downloads it, and installs it when you quit/);
    expect(updateLine("off")).toBe("Kyro Desktop asks GitHub only when you press Check now.");
    for (const m of ["notify", "auto"] as const) expect(updateLine(m)).toContain("nothing about you or your work");
    expect(privacyURL).toBe("https://github.com/sirxsniper/kyro-harness/blob/main/docs/PRIVACY.md");
  });
});
