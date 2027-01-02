// A mock of the engine's settings for the settings dev page: /settings'
// rows from a state that changes, each row's own picker or field as the
// core opens it (desktop.setting), the answers applied with the engine's
// notices and its back() to the Settings list, the servers' sign-in box,
// remote control, and the first run's steps (trust, connect, sign in,
// model, mode). Dev only: the page adds it to a mock core's scenarios.

import type { MockCore, Scenario } from "../../../lib/backend/mock/core";
import type { SessionCommand } from "../../../lib/contract";

type Opt = { label: string; description?: string; current?: boolean; group?: string };
type OnPick = (i: number, label: string, action?: string, text?: string) => unknown;
type OnText = (text: string) => unknown;

export function mockEngine(core: MockCore, opts: { firstRun?: boolean } = {}): Scenario {
  const st = {
    mode: "Ask",
    alerts: "on",
    format: false,
    planreview: false,
    benchopen: true,
    idle: 3,
    ctxlimit: 0,
    allowDisasters: false,
    sandbox: false,
    extra: ["D:\\Caches\\npm"],
    exa: "",
    searxng: "",
    ultracode: false,
    filters: true,
    model: "Kyro console/velo",
    vision: "",
    submodel: "",
    agents: "auto (3 on the Kyro console)",
    effort: "default (high)",
    idlecompact: "after 10 min idle, past 15%",
    servers: [
      { name: "Kyro console", url: "https://kyro.skynest.uk/v1", acct: "Signed in as Daniel (owner) · sign-in ends 24 Feb 2027" },
      { name: "llama.cpp", url: "http://localhost:8081/v1", acct: "no key" },
      { name: "OpenRouter", url: "https://openrouter.ai/api/v1", acct: "key ••••abcd" },
    ],
    rules: [
      { text: "Run npm test", kind: "allow", scope: "yours" },
      { text: "Run git push", kind: "ask", scope: "yours" },
      { text: "Change files matching .env*", kind: "deny", scope: "yours" },
      { text: "Make edits", kind: "allow", scope: "this project, only here" },
    ],
    trusted: ["D:\\Projects\\kyro-console", "D:\\Projects\\kyro-harness", "D:\\Projects\\poll-app"],
    mcp: [
      { name: "github", state: "12 tools, signed in", source: "user", on: true },
      { name: "searxng", state: "failed: connection refused", source: "user", on: true },
      { name: "postgres", state: "off", source: "project", on: false },
    ],
  };
  const waiting = new Map<string, { pick?: OnPick; text?: OnText; options?: Opt[] }>();
  const onOff = (b: boolean) => (b ? "on" : "off");

  const rows = () => [
    {
      name: "Model",
      rows: [
        { key: "model", label: "Model", value: st.model },
        { key: "vision", label: "Vision model", value: st.vision || "automatic (a model on your servers that reads images)" },
        { key: "submodel", label: "Subagent model", value: st.submodel || "same as main" },
        { key: "agents", label: "Subagents at once", value: st.agents },
        { key: "effort", label: "Reasoning effort", value: st.effort },
        { key: "ultracode", label: "Ultracode", value: st.ultracode ? "on: extra passes, slower and smarter" : "off" },
        { key: "filters", label: "Filter", value: st.filters ? "on" : "off: the replies are uncensored" },
        { key: "ctxlimit", label: "Context window", value: st.ctxlimit ? `at most ${st.ctxlimit / 1000}k tokens` : "all the server reports" },
      ],
    },
    {
      name: "Behaviour",
      rows: [
        { key: "mode", label: "Default mode", value: st.mode },
        { key: "thinking", label: "Thinking", value: "collapsed", desktop: "own" },
        { key: "alerts", label: "Alerts", value: { on: "bell and notification", bell: "bell only", off: "off" }[st.alerts] },
        { key: "idlecompact", label: "Compact when idle", value: st.idlecompact },
        { key: "format", label: "Format after edits", value: st.format ? "on: the project's formatter after each edit" : "off" },
        { key: "planreview", label: "Review plans before approval", value: st.planreview ? "on: a fresh reviewer reads each plan first" : "off" },
        { key: "benchopen", label: "Open bench results in the browser", value: st.benchopen ? "on: what a bench made, then its report" : "off: the card gives the paths" },
        { key: "idle", label: "Wait for a silent server", value: `${st.idle} min` },
        { key: "updates", label: "Updates", value: "tell me", desktop: "hidden" },
      ],
    },
    { name: "Screen", rows: [{ key: "motion", label: "Motion", value: "full", desktop: "own" }] },
    {
      name: "Connections",
      rows: [
        { key: "servers", label: "Servers and keys", value: `${st.servers.length} servers` },
        { key: "exa", label: "Web search key (Exa)", value: st.exa ? "key ••••" + st.exa.slice(-4) : "not needed: only the fallback" },
        { key: "searxng", label: "SearXNG address (optional)", value: st.searxng || "none: not needed with a Kyro console" },
        { key: "mcp", label: "MCP servers", value: `${st.mcp.filter((m) => m.on).length} connected · turn on or off, reconnect, sign in` },
        { key: "skills", label: "Skills", value: "6 · view only" },
        { key: "hooks", label: "Hooks", value: "2 · view only" },
        { key: "plugins", label: "Plugins", value: "3 · turn on or off" },
      ],
    },
    {
      name: "Safety",
      rows: [
        { key: "rules", label: "Permission rules", value: `${st.rules.filter((r) => r.scope === "yours").length} yours · ${st.rules.filter((r) => r.scope !== "yours").length} this project` },
        { key: "trusted", label: "Trusted folders", value: String(st.trusted.length) },
        { key: "disasters", label: "Disaster block in Bypass mode", value: st.allowDisasters ? "off (dangerous)" : "on" },
        { key: "sandbox", label: "Sandbox", value: st.sandbox ? (st.extra.length ? `on · ${st.extra.length} extra folder${st.extra.length === 1 ? "" : "s"}` : "on") : "off" },
      ],
    },
  ];

  function picker(title: string, options: Opt[], onPick: OnPick, extra: Record<string, unknown> = {}): string {
    const id = core.add("picker", { title, options: options.map((o, i) => ({ id: "i" + i, ...o })), selected: "i" + Math.max(0, options.findIndex((o) => o.current)), ...extra });
    waiting.set(id, { pick: onPick, options });
    return id;
  }

  function field(label: string, onText: OnText, extra: Record<string, unknown> = {}): string {
    const id = core.add("field", { label, text_max: 4096, ...extra });
    waiting.set(id, { text: onText });
    return id;
  }

  const say = (text: string, level = "ok") => core.add("notice", { text, level });
  const back = () => picker("Settings", rows().flatMap((g) => g.rows.map((r) => ({ label: r.label, description: r.value, group: g.name }))), () => undefined);
  const onOffPicker = (title: string, on: string, off: string, cur: boolean, set: (v: boolean) => void, word: string) =>
    picker(
      title,
      [
        { label: "On", description: on, current: cur },
        { label: "Off", description: off, current: !cur },
      ],
      (i) => {
        set(i === 0);
        say(`${word}: ${onOff(i === 0)}`);
        back();
      },
    );

  function open(key: string): string | undefined {
    switch (key) {
      case "mode":
        return picker(
          "Default mode",
          [
            { label: "Ask", description: "reads freely; asks before every edit and any command that can change something", current: st.mode === "Ask" },
            { label: "Auto", description: "asks only before deleting, pushing, stopping, system changes", current: st.mode === "Auto" },
          ],
          (_, l) => {
            st.mode = l;
            core.setControl("mode", l.toLowerCase());
            back();
          },
          { note: "Bypass is for one session at a time: Shift+Tab or /mode bypass." },
        );
      case "alerts":
        return picker(
          "When Kyro needs you or long work ends",
          [
            { label: "Bell and notification", current: st.alerts === "on" },
            { label: "Bell only", current: st.alerts === "bell" },
            { label: "Off", current: st.alerts === "off" },
          ],
          (i, l) => {
            st.alerts = ["on", "bell", "off"][i];
            say("Alerts: " + l.toLowerCase());
            back();
          },
        );
      case "format":
        return onOffPicker("Format each file Kyro writes with the project's formatter", "gofmt, ruff…", "files stay as written", st.format, (v) => (st.format = v), "Format after edits");
      case "planreview":
        return onOffPicker("Review each plan before you are asked to approve it", "a fresh reviewer", "you read it", st.planreview, (v) => (st.planreview = v), "Review plans before approval");
      case "benchopen":
        return onOffPicker("Open bench results in the browser", "opens them", "the card gives the paths", st.benchopen, (v) => (st.benchopen = v), "Open bench results in the browser");
      case "ultracode":
        return onOffPicker("Ultracode for Velo", "extra passes, slower and smarter", "the usual passes", st.ultracode, (v) => (st.ultracode = v), "Ultracode");
      case "filters":
        return onOffPicker("Filter for Velo", "the model's filter applies", "the replies are uncensored", st.filters, (v) => (st.filters = v), "Filter");
      case "disasters":
        return picker(
          "Block disasters (rm -rf /, wiping a disk) even in Bypass mode?",
          [
            { label: "On", description: "recommended", current: !st.allowDisasters },
            { label: "Off", description: "Bypass can do anything, even destroy the system", current: st.allowDisasters },
          ],
          (i) => {
            st.allowDisasters = i === 1;
            say(`Disaster block: ${i === 0 ? "on" : "off"} (applies from the next start).`, i === 0 ? "ok" : "warn");
            back();
          },
        );
      case "idle":
        return picker(
          "How long to wait when the server sends nothing (long reasoning keeps the line busy)",
          [2, 3, 5, 10, 20, 30].map((n) => ({ label: `${n} min`, description: n === 3 ? "default" : "", current: n === st.idle })),
          (_, l) => {
            st.idle = parseInt(l);
            say(`Waiting up to ${st.idle} min for a silent server.`);
            back();
          },
        );
      case "ctxlimit":
        return picker(
          "Context window Kyro uses",
          [{ label: "All of it", description: "all 256k the server reports", current: !st.ctxlimit }, ...[32, 64, 128].map((k) => ({ label: `${k}k`, description: "compacts sooner", current: st.ctxlimit === k * 1000 }))],
          (i, l) => {
            st.ctxlimit = i === 0 ? 0 : parseInt(l) * 1000;
            say(st.ctxlimit ? `Context window: at most ${l} tokens.` : "Context window: all the server reports.");
            back();
          },
        );
      case "effort":
        return picker(
          "Reasoning effort for new sessions",
          ["Default", "Low", "Medium", "High", "Extra high", "Off"].map((l) => ({ label: l, current: st.effort.startsWith(l.toLowerCase()) })),
          (_, l) => {
            st.effort = l.toLowerCase();
            say("Reasoning effort: " + st.effort);
            back();
          },
        );
      case "agents":
        return picker(
          "Subagents at once",
          ["Automatic", "0", "1", "2", "3", "4", "8"].map((l) => ({ label: l })),
          (_, l) => {
            st.agents = l.toLowerCase();
            back();
          },
          { note: "The Kyro console sets 3 at once for Velo." },
        );
      case "model":
      case "vision":
      case "submodel":
        return picker(
          key === "model" ? "Which model?" : key === "vision" ? "Which model describes pictures?" : "Which model do helpers start on?",
          [
            ...(key === "submodel" ? [{ label: "Same as main" }] : key === "vision" ? [{ label: "Automatic" }] : []),
            { label: "Velo", description: "256k · tools · vision · ● loaded", group: "Kyro console", current: key === "model" },
            { label: "Nova", description: "1M · tools · not loaded", group: "Kyro console" },
            { label: "qwen3.8-flash-next", description: "256k · tools", group: "llama.cpp" },
            { label: "anthropic/claude-opus-4.6", description: "1M · tools · vision", group: "OpenRouter" },
          ],
          (_, l) => {
            if (key === "model") st.model = l === "Velo" ? "Kyro console/velo" : l;
            else if (key === "vision") st.vision = l === "Automatic" ? "" : l;
            else st.submodel = l === "Same as main" ? "" : l;
            say(`${key === "model" ? "Model" : key === "vision" ? "Vision model" : "Subagent model"}: ${l}`);
            back();
          },
          { filter: true, actions: key === "model" ? [{ id: "v", label: "Use as the vision model" }] : undefined },
        );
      case "idlecompact":
        return picker(
          "Compact the conversation when nothing has happened for",
          ["Off", "after 5 min", "after 10 min", "after 20 min", "after 30 min", "after 60 min"].map((l) => ({ label: l })),
          (_, l) => {
            if (l === "Off") {
              st.idlecompact = "off";
              say("Compact when idle: off");
              back();
              return;
            }
            picker("…once the conversation fills at least", ["10%", "15%", "25%", "40%"].map((p) => ({ label: p })), (_, p) => {
              st.idlecompact = `${l} idle, past ${p}`;
              say("Compact when idle: " + st.idlecompact);
              back();
            });
          },
        );
      case "exa":
        return field(
          "Exa API key (optional)",
          (v) => {
            st.exa = v;
            say(v ? "Exa key saved (applies from the next start)." : "Using Exa's free access (applies from the next start).");
          },
          {
            mask: true,
            hint: "Web search goes through your Kyro console's free search (or the SearXNG address) first; Exa is only the fallback. Leave empty to use Exa's free access. The key goes to Windows Credential Manager.",
          },
        );
      case "searxng":
        return field(
          "SearXNG address (optional)",
          (v) => {
            if (!v) {
              st.searxng = "";
              return void say("No SearXNG address: searches go to the Kyro console, then Exa.");
            }
            let u: URL | undefined;
            try {
              u = new URL(v);
            } catch {
              u = undefined;
            }
            if (!u || !/^https?:$/.test(u.protocol) || !u.hostname || u.search || u.hash || u.username) {
              return void say("Not a SearXNG address: give an http or https address, e.g. http://192.168.1.20:8888.", "error");
            }
            st.searxng = (u.protocol + "//" + u.host + u.pathname).replace(/\/+$/, "");
            say(`SearXNG address saved: ${st.searxng} (searches use it within a minute).`);
          },
          {
            ...(st.searxng ? { value: st.searxng } : {}),
            hint: "A SearXNG with its JSON format on, e.g. http://192.168.1.20:8888: searched when the Kyro console does not answer, before Exa. Leave empty for none.",
          },
        );
      case "servers":
        return picker(
          "Servers and keys",
          [...st.servers.map((s) => ({ label: s.name, description: s.url + " · " + s.acct })), { label: "Add a server", description: "Kyro, a cloud provider, an open-source server or any address" }],
          (i, l) => {
            if (i === st.servers.length) return void connect(false);
            const s = st.servers[i];
            const kyro = s.name === "Kyro console";
            picker(
              s.name + " · " + s.url,
              kyro
                ? [
                    { label: "Test the connection" },
                    { label: "Sign in with your Kyro account (recommended)", description: "confirm a code in your browser" },
                    { label: "Use an API key", description: "a key from the console's Connect page" },
                    { label: "Sign out", description: "this computer's sign-in ends, on the console too" },
                    { label: "Change the address" },
                    { label: "Remove this server" },
                  ]
                : [{ label: "Test the connection" }, { label: "Set or change the key" }, { label: "Change the address" }, { label: "Remove this server" }],
              async (_, act) => {
                if (act === "Test the connection") {
                  say(`Testing ${l}…`, "info");
                  await core.wait(600);
                  say(`${l} answers · 38 ms · ${kyro ? "Velo, Nova" : "1 model"}`);
                } else if (act.startsWith("Sign in")) await signIn(s);
                else if (act === "Sign out") {
                  s.acct = "not signed in";
                  say("Signed out of " + l + ".");
                } else if (act === "Use an API key" || act === "Set or change the key")
                  field("Key for " + l, (v) => {
                    s.acct = v ? "key ••••" + v.slice(-4) : "no key";
                    say("Key saved for " + l + " (applies from the next start).");
                  }, { mask: true, hint: "Leave empty for none. Stored in Windows Credential Manager." });
                else if (act === "Change the address")
                  field("Address for " + l, (v) => {
                    s.url = v;
                    say(`${l} now points at ${v} (applies from the next start).`);
                  }, { value: s.url, hint: "An IP and port (192.168.1.20:8080) or a URL; /v1 is added when there is no path." });
                else if (act === "Remove this server")
                  picker(`Remove ${l}?`, [{ label: "Remove it", description: "its key is deleted from this computer" }, { label: "Keep it" }], (j) => {
                    if (j === 0) {
                      st.servers = st.servers.filter((x) => x !== s);
                      say(`Removed ${l}.`);
                    }
                  });
              },
              { labelMax: 46 },
            );
          },
        );
      case "mcp":
        return picker(
          "MCP servers · enter shows what you can do with one",
          [...st.mcp.map((m) => ({ label: m.name, description: m.state + " · " + m.source })), { label: "Show them all", description: "with their tools and where each runs" }],
          (i, l) => {
            const m = st.mcp[i];
            if (!m) return;
            picker(
              "MCP server " + l + " · " + m.state,
              m.on
                ? [{ label: "Show its tools" }, { label: "Reconnect" }, { label: "Turn off" }, { label: "Sign in", description: "in your browser" }, { label: "Sign out" }]
                : [{ label: "Turn on" }],
              (_, act) => {
                if (act === "Turn off") Object.assign(m, { on: false, state: "off" });
                if (act === "Turn on") Object.assign(m, { on: true, state: "3 tools" });
                say(`${l}: ${act.toLowerCase()}.`);
              },
            );
          },
        );
      case "rules":
        return picker(
          "Permission rules",
          st.rules.map((r) => ({ label: r.text, description: `${r.kind} · ${r.scope} · enter to remove` })),
          (i) => {
            const r = st.rules[i];
            st.rules = st.rules.filter((x) => x !== r);
            say(`Removed the rule: ${r.text} (${r.kind}).`);
            back();
          },
        );
      case "trusted":
        return picker(
          "Trusted folders",
          st.trusted.map((f) => ({ label: f, description: "enter to stop trusting it" })),
          (_, f) => {
            st.trusted = st.trusted.filter((x) => x !== f);
            say(`No longer trusted: ${f}. Kyro asks again next time it starts there.`);
            back();
          },
        );
      case "sandbox":
        return picker(
          "Have the system hold the commands Kyro runs to the project?",
          [
            { label: "Off", description: "the permission checks alone judge commands", current: !st.sandbox },
            { label: "On", description: "commands write only to the project, temp folders and build caches", current: st.sandbox },
            { label: "Extra folders", description: st.extra.join(", ") || "none: more folders commands may write to" },
          ],
          (i) => {
            if (i === 2)
              return void field("Extra folders for the sandbox", (v) => {
                st.extra = v.split(",").map((s) => s.trim()).filter(Boolean);
                say("Sandbox folders: " + (st.extra.join(", ") || "none") + " (applies from the next start).");
                back();
              }, { value: st.extra.join(", "), hint: "Whole paths, with commas between them." });
            st.sandbox = i === 1;
            say(`Sandbox ${st.sandbox ? "on" : "off"}: not enforced on Windows yet (applies from the next start).`, st.sandbox ? "warn" : "ok");
            back();
          },
          { note: "Windows: not enforced yet.", wrap: true },
        );
      case "skills":
      case "hooks":
        core.add("command_output", { text: key === "hooks" ? "Hooks\n\n  post_tool  edit|write_file  gofmt -w {file}\n  stop       notify-send done" : "Skills\n\n  create-skill, git" });
        return undefined;
      case "plugins":
        return picker("Plugins · enter turns one on or off; /reload applies it", [{ label: "git-tools", description: "on · user · 1 skill · 1 command" }], (_, l) => say(`${l} turned off; /reload applies it.`));
    }
    return undefined;
  }

  async function signIn(s?: { name: string; acct: string }) {
    say("Asking kyro.skynest.uk for a sign-in code…", "info");
    await core.wait(500);
    const title = (n: number) =>
      "Sign in to your Kyro console\n\n╭──────────────────────────────────────────╮\n│  Code     WXYZ-4821                      │\n│  Address  https://kyro.skynest.uk/device │\n╰──────────────────────────────────────────╯\n\nThe page is open in your browser: check the code matches, then confirm it.\n\n" +
      "⠋⠙⠹⠸"[n % 4] + " Waiting for you to confirm · the code works for 9 min";
    let stopped = false;
    const id = picker(title(0), [{ label: "Open the page again", description: "in your browser" }, { label: "Stop", description: "stop waiting; nothing is saved" }], (i) => {
      if (i === 1) {
        stopped = true;
        say("Sign-in stopped. Nothing was saved.", "info");
      }
    });
    for (let n = 1; n < 20 && !stopped; n++) {
      await core.wait(250);
      if (!stopped) core.update(id, { title: title(n) });
    }
    if (stopped) return;
    core.update(id, { resolved: { by: "cancelled" } });
    waiting.delete(id);
    if (s) s.acct = "Signed in as Daniel (owner) · sign-in ends 24 Feb 2027";
    say("Signed in as Daniel (owner).");
  }

  /** The connect step: the ways, then each way's own steps. */
  function connect(first: boolean) {
    picker(
      first ? "Welcome to Kyro Desktop. Connect a model server to start." : "Connect a model server",
      [
        { label: "llama.cpp on this computer", description: "http://localhost:8081/v1 · 5 models" },
        { label: "Kyro", description: "your Kyro console: sign in with your Kyro account, or an API key" },
        { label: "A cloud provider", description: "OpenAI, Anthropic, Google Gemini, xAI, DeepSeek, Mistral, Qwen, OpenRouter, Groq and more" },
        { label: "An open-source server", description: "llama.cpp, Ollama, LM Studio, vLLM, SGLang, LocalAI, Jan and more, on this computer or another" },
        { label: "Any server by address", description: "An IP and port or an address, and a key if it needs one" },
      ],
      (i) => {
        if (i === 1)
          picker(
            "How do you want to connect to https://kyro.skynest.uk/v1?",
            [
              { label: "Sign in with your Kyro account (recommended)", description: "confirm a code in your browser" },
              { label: "Use an API key", description: "a key from the console's Connect page" },
            ],
            async (j) => {
              if (j === 0) await signIn();
              else await new Promise<void>((r) => field("API key for Kyro", () => r(), { mask: true, hint: "A key from the console's Connect page." }));
              models(first);
            },
          );
        else if (i === 2)
          picker(
            "Which cloud provider?",
            ["OpenAI", "Anthropic", "Google Gemini", "xAI", "DeepSeek", "Mistral", "OpenRouter", "Groq"].map((l) => ({ label: l, description: l === "OpenAI" ? "$OPENAI_API_KEY is set" : "" })),
            (_, l) =>
              field("API key for " + l, () => field("Connected, 12 models. Name this server", () => models(first), { value: l }), {
                mask: true,
                hint: "Stored in Windows Credential Manager, never in a settings file.",
              }),
          );
        else if (i === 3)
          picker(
            "Which server? It can run on this computer or another one.",
            ["llama.cpp 8080", "Ollama 11434", "LM Studio 1234", "vLLM 8000", "SGLang 30000"].map((l) => ({ label: l.split(" ")[0], description: "port " + l.split(" ")[1] })),
            (_, l) => field("Address of the " + l + " server", () => field("Connected, 5 models. Name this server", () => models(first), { value: l + " on MATRIX" }), { value: "localhost:8080" }),
          );
        else if (i === 4) field("Address of the server", () => models(first), { value: "localhost:8080" });
        else models(first);
      },
      { labelMax: 26 },
    );
  }

  function models(first: boolean) {
    picker(
      "Choose a model to start.",
      [
        { label: "Velo", description: "256k · tools · vision · ● loaded" },
        { label: "Nova", description: "1M · tools · not loaded" },
      ],
      (_, l) => {
        core.status({ model_name: l, model: l.toLowerCase(), provider: "Kyro console", model_loaded: true, state: "idle" });
        say(`Model: ${l} on the Kyro console.`);
        if (first) mode();
      },
    );
  }

  function mode() {
    picker(
      "How much should Kyro ask you? (Shift+Tab changes it any time)",
      [
        { label: "Ask", description: "reads freely; asks before every edit and any command that can change something" },
        { label: "Auto", description: "free hand; asks before deleting, pushing, stopping, system changes" },
      ],
      (_, l) => {
        core.setControl("mode", l.toLowerCase());
        say(`${l}: ${l === "Ask" ? "Kyro asks before every edit." : "free hand in the project."}`);
      },
      { note: "Bypass is for one session at a time: Shift+Tab or /mode bypass.", wrap: true },
    );
  }

  if (opts.firstRun) {
    core.status({ state: "no_model", model_name: undefined, model: undefined });
    setTimeout(() => {
      picker(
        "Do you trust the files in this folder?\n" +
          core.folder +
          "\n\nKyro will read files and run commands here, and edit them when you allow it.\nFiles in this folder (KYRO.md, AGENTS.md, CLAUDE.md, .kyro/settings.json, .kyro/commands) can change what Kyro does.",
        [{ label: "Yes, trust this folder" }, { label: "No, exit" }],
        (i) => {
          if (i === 1) {
            core.events({ type: "state" });
            return;
          }
          say("Folder trusted.");
          connect(true);
        },
        { required: true },
      );
    }, 60);
  }

  return async ({ cmd }: { cmd: SessionCommand }) => {
    if (cmd.type === "desktop.settings") {
      core.ack(cmd, { status: "accepted", what: "done", result: { groups: rows() } });
      return true;
    }
    if (cmd.type === "desktop.setting") {
      const id = open(cmd.name);
      if (id) core.ack(cmd, { status: "prompt", what: "done", prompt_id: id });
      else core.ack(cmd, { status: "accepted", what: "done" });
      return true;
    }
    if (cmd.type === "run_command") {
      switch (cmd.name) {
        case "remote-control":
          if (cmd.args === "off") {
            core.setState({ desktop: { ...core.state.desktop, remote: { state: "ended" } } });
            say("Remote control is off.");
          } else {
            core.setState({ desktop: { ...core.state.desktop, remote: { state: "connecting" } } });
            setTimeout(() => {
              core.setState({ desktop: { ...core.state.desktop, remote: { state: "connected", url: "https://kyro.skynest.uk/rc/7f3a9c2e41", viewers: 0 } } });
              say("Remote control on: kyro.skynest.uk/rc/7f3a9c2e41");
            }, 700);
          }
          core.ack(cmd, { status: "accepted", what: "ran" });
          return true;
        case "reload":
          say("Reloaded: 1 skill, 2 commands and 1 MCP server changed.");
          core.ack(cmd, { status: "accepted", what: "ran" });
          return true;
        case "debug":
          say("Saved a bug report in C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop\\logs\\debug-2026-12-26-0512.");
          core.ack(cmd, { status: "accepted", what: "ran" });
          return true;
        case "connect":
          connect(false);
          core.ack(cmd, { status: "prompt", what: "ran" });
          return true;
        case "instructions": {
          const id = picker(
            "Instructions Kyro follows · Kyro asks you before it changes them",
            [
              { label: "Your instructions", description: "every project · 6 lines" },
              { label: "This project's instructions", description: "KYRO.md · 24 lines" },
            ],
            (_, l) =>
              picker(l + " · …\\KYRO.md", [{ label: "Add a line", description: "written at the end" }, { label: "Open in code", description: "change anything" }, { label: "Show", description: "what Kyro reads" }, { label: "Back" }], (_, a) => {
                if (a === "Add a line") field("Add to " + l, (v) => say(`Added to ${l}: ${v}. Kyro follows it from your next message.`), { hint: "one instruction, as you would tell a colleague" });
                else if (a === "Show") core.add("command_output", { text: "## How I work\n- Short answers.\n- Test servers never on port 8080.\n- Fix the cause; never just turn a failing check off." });
              }),
          );
          core.ack(cmd, { status: "prompt", what: "ran", prompt_id: id });
          return true;
        }
      }
      return false;
    }
    if (cmd.type === "answer" && waiting.has(cmd.request_id)) {
      const w = waiting.get(cmd.request_id)!;
      waiting.delete(cmd.request_id);
      const i = cmd.option_id ? Number(cmd.option_id.slice(1)) : -1;
      const label = w.options?.[i]?.label ?? "";
      core.update(cmd.request_id, {
        resolved: cmd.dismiss ? { by: "remote", command_id: cmd.id, dismissed: true } : { by: "remote", command_id: cmd.id, option_id: cmd.option_id, text: cmd.text, label },
      });
      core.ack(cmd, { status: "accepted", what: "answered" });
      if (cmd.dismiss) {
        if (w.text) say("Cancelled.", "info");
        return true;
      }
      await core.wait(30);
      if (w.pick) await w.pick(i, label, cmd.action, cmd.text);
      else if (w.text) await w.text(cmd.text ?? "");
      return true;
    }
    return false;
  };
}
