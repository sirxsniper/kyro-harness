// The mock backend: the Backend interface with scripted data, for work and
// tests in a plain browser. Its sessions are MockCores that answer the
// session protocol as a real core does (core.ts, scenarios/).

import type {
  Backend,
  BackendEvents,
  BootInfo,
  Conversation,
  OpenSessionRequest,
  Prefs,
  Project,
  SessionInfo,
} from "../../contract";
import { defaultPrefs } from "../../contract";
import { MockCore } from "./core";
import { allScenarios } from "./scenarios";
import { mockSetup } from "./setup";
import { mockSkills } from "./skills";

type Listener = (payload: unknown) => void;

const now = Date.now();
const conv = (title: string, minutesAgo: number, turns: number, path: string): Conversation => ({
  path,
  id: path.slice(-12, -6),
  title,
  named: false,
  started: now - minutesAgo * 60000,
  updated: now - minutesAgo * 60000,
  turns,
  fork: false,
});

function mockProjects(): Project[] {
  return [
    {
      folder: "D:\\Projects\\kyro-console", name: "kyro-console", pinned: true, lastOpened: now - 60000, missing: false, trusted: true, branch: "dark-settings", live: [],
      recent: [
        conv("Dark mode for the settings page", 3, 6, "C:\\mock\\sessions\\kyro-console\\2026-12-26T01-02-03.jsonl"),
        conv("Fix the login redirect", 120, 9, "C:\\mock\\sessions\\kyro-console\\2026-12-25T23-02-03.jsonl"),
        conv("Members page paging", 1440, 4, "C:\\mock\\sessions\\kyro-console\\2026-12-25T01-02-03.jsonl"),
      ],
    },
    { folder: "D:\\Projects\\kyro-harness", name: "kyro-harness", pinned: false, lastOpened: now - 86400000, missing: false, trusted: true, branch: "main", live: [], recent: [] },
    { folder: "D:\\Projects\\poll-app", name: "poll-app", pinned: false, lastOpened: now - 3 * 86400000, missing: false, trusted: false, live: [], recent: [] },
  ];
}

export interface MockOptions {
  /** 0: no delays (tests); 1: real time. */
  speed?: number;
  firstRun?: boolean;
}

export function mockBackend(opts: MockOptions = {}): Backend & { cores: Map<string, MockCore> } {
  const listeners = new Map<string, Set<Listener>>();
  const emit = (name: string, payload: unknown) => listeners.get(name)?.forEach((f) => f(payload));
  let prefs: Prefs = defaultPrefs();
  try {
    const saved = localStorage.getItem("kd-mock-prefs");
    if (saved) prefs = { ...prefs, ...JSON.parse(saved) };
  } catch {
    /* no storage: the defaults */
  }
  let projects = opts.firstRun ? [] : mockProjects();
  const cores = new Map<string, MockCore>();
  const infos = new Map<string, SessionInfo>();
  let next = 0;

  const later = (f: () => void) => setTimeout(f, opts.speed === 0 ? 0 : 20);

  const b: Backend & { cores: Map<string, MockCore> } = {
    cores,
    async boot(): Promise<BootInfo> {
      return {
        app: { name: "Kyro Desktop", version: "0.1.4-mock", coreVersion: "mock", platform: "windows", home: "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop", dev: true, isolated: false, portable: false },
        prefs,
        window: { maximised: false, fullscreen: false, focused: true, name: "main" },
        projects,
        sessions: [...infos.values()].filter((s) => s.state !== "ended"),
        firstRun: projects.length === 0,
        open: {},
      };
    },
    async setPrefs(p) {
      prefs = { ...prefs, ...p, keys: { ...prefs.keys, ...(p.keys ?? {}) } };
      try {
        localStorage.setItem("kd-mock-prefs", JSON.stringify(prefs));
      } catch {
        /* no storage */
      }
      emit("kd:prefs", prefs);
      return prefs;
    },
    async window(action) {
      if (action === "close") {
        const working = [...cores.values()].filter((c) => c.state.status.state === "working").map((c) => infos.get(c.id)!);
        if (working.length && prefs.closeWhileWorking === "ask") {
          const info = { maximised: false, fullscreen: false, focused: true, name: "main", closing: true, working };
          later(() => emit("kd:window", info));
          return info;
        }
      }
      return { maximised: false, fullscreen: false, focused: true, name: "main" };
    },
    async quit(force) {
      const working = [...cores.values()].filter((c) => c.state.status.state === "working").map((c) => infos.get(c.id)!);
      if (working.length && !force) return { quitting: false, working };
      return { quitting: true, working: [] };
    },
    async openExternal(url) {
      window.open(url, "_blank", "noopener");
    },
    async openPath() {},
    async pickFolder() {
      return "D:\\Projects\\poll-app";
    },
    async pickFiles() {
      return ["D:\\Projects\\kyro-console\\web\\settings.css"];
    },
    async pickSave(req) {
      return "D:\\Projects\\" + (req.filename || "export.md");
    },
    async saveBlob(req) {
      return "C:\\Users\\you\\Music\\" + req.name;
    },
    async clipboardWrite(text) {
      try {
        await navigator.clipboard.writeText(text);
      } catch {
        /* no clipboard in this browser */
      }
    },
    async editText(text) {
      return `${text} (edited in the mock's editor)`;
    },
    async update() {
      return { current: "0.1.4-mock", latest: "0.1.5", available: true, state: "idle", notes: "- Faster start" };
    },
    async installUpdate() {},
    async installVersion() {},
    async importOffer() {
      return {
        available: !prefs.importDeclined, declined: !!prefs.importDeclined, from: "C:\\Users\\you\\.kyro",
        servers: [
          { name: "Kyro", kind: "openai", preset: "kyro", url: "https://kyro.skynest.uk/v1", hasKey: false, signedIn: true, account: "Daniel", exists: false },
          { name: "OpenAI", kind: "openai", preset: "openai", url: "https://api.openai.com/v1", hasKey: true, signedIn: false, exists: false },
        ],
        instructions: true, skills: 4, commands: 2, agents: 1, guides: 0, mcpServers: 2, plugins: 0, memory: 3, memory_shared: true, plugins_shared: 3, exaKey: true, settings: true,
      };
    },
    async import(choice) {
      return {
        copied: choice.servers.map((s) => "Server " + s + (s === "OpenAI" ? " with its key." : ".")),
        problems: choice.servers.includes("Kyro")
          ? ["Kyro: sign in to it again in Kyro Desktop (Settings › Servers). A Kyro sign-in belongs to one app: a shared copy would sign Kyro Code out."]
          : [],
      };
    },
    async declineImport() {
      prefs = { ...prefs, importDeclined: true };
    },
    async projects() {
      return projects;
    },
    async addProject(folder) {
      const p: Project = { folder, name: folder.split(/[\\/]/).pop() || folder, pinned: false, lastOpened: Date.now(), missing: false, trusted: false, live: [], recent: [] };
      projects = [p, ...projects.filter((x) => x.folder !== folder)];
      emit("kd:projects", null);
      return p;
    },
    async forgetProject(folder) {
      projects = projects.filter((x) => x.folder !== folder);
      emit("kd:projects", null);
    },
    async pinProject(folder, pinned) {
      projects = projects.map((x) => (x.folder === folder ? { ...x, pinned } : x));
      emit("kd:projects", null);
    },
    async conversations(folder) {
      return projects.find((p) => p.folder === folder)?.recent ?? [];
    },
    async renameConversation() {},
    async deleteConversation() {},
    async searchConversations(folder, q) {
      return (projects.find((p) => p.folder === folder)?.recent ?? []).filter((c) => c.title.toLowerCase().includes(q.toLowerCase()));
    },
    async conversationTurns(path) {
      const c = projects.flatMap((p) => p.recent).find((x) => x.path === path);
      if (!c) throw new Error("that is not a saved conversation of this app's");
      const media = "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop\\media\\kyro-console\\";
      return [
        { index: 0, user: c.title, replies: ["I'll start with the settings page: the form reads its colours from fixed values."], tools: 4 },
        {
          index: 1,
          user: "Keep the toggle's choice when the page reloads",
          replies: ["Done: the choice is saved on the member's profile, and the page reads it before it draws."],
          tools: 6,
          // what its Kyro Cloud calls made (the sessions view lists them with Open and Show in folder)
          media: [
            { kind: "picture", path: media + "2026-12-26-010500-toggle-icon.png", name: "2026-12-26-010500-toggle-icon.png", title: "A toggle icon" },
            { kind: "song", path: media + "2026-12-26-011000-night-mode.mp3", name: "2026-12-26-011000-night-mode.mp3", title: "Night Mode", seconds: 119.6 },
          ],
        },
        { index: 2, user: "Run the tests again", replies: ["npm test: 18 passed."], tools: 1 },
      ];
    },
    async openSession(req: OpenSessionRequest) {
      next += 1;
      const id = "s" + next;
      const info: SessionInfo = { id, folder: req.folder, pid: 4242 + next, conversation: "", state: "starting", started: Date.now() };
      infos.set(id, info);
      const core = new MockCore(id, req.folder, (frame) => emit("kd:frame", { session: id, frame }));
      core.speed = opts.speed ?? 1;
      core.scenarios = allScenarios();
      cores.set(id, core);
      emit("kd:session", { session: id, what: "started", info });
      later(() => {
        info.state = "ready";
        emit("kd:session", { session: id, what: "ready", info });
        core.start();
        if (req.message) core.handle({ type: "send_message", id: "first", text: req.message });
      });
      return info;
    },
    async sessions() {
      return [...infos.values()].filter((s) => s.state !== "ended");
    },
    async closeSession(id, force) {
      const core = cores.get(id);
      const info = infos.get(id);
      if (!core || !info) return { closed: true, working: false };
      if (core.state.status.state === "working" && !force) return { closed: false, working: true };
      core.stop();
      info.state = "ended";
      info.why = "closed"; // as the backend: every window takes it off its list
      emit("kd:frame", { session: id, frame: { t: "bye", why: "ended" } });
      emit("kd:session", { session: id, what: "ended", info });
      cores.delete(id);
      return { closed: true, working: false };
    },
    async command(id, cmd) {
      const core = cores.get(id);
      if (!core) throw new Error(`no session ${id} is running`);
      later(() => void core.handle(cmd));
    },
    async complete(id, what, query) {
      const core = cores.get(id);
      if (!core) throw new Error(`no session ${id} is running`);
      return what === "file"
        ? ["web/settings.css", "web/settings.js", "KYRO.md"].filter((f) => f.includes(query)).map((f) => ({ value: f, label: f.split("/").pop(), detail: f }))
        : [{ value: "Add a dark mode toggle to the settings page", label: "Add a dark mode toggle…" }];
    },
    async focus() {},
    async attach(paths) {
      // As the backend: pictures and texts are attached (a ref), anything
      // else (or a folder) is mentioned as @path.
      return paths.map((p, i) => {
        const name = p.split(/[\\/]/).pop() || p;
        const ext = (name.split(".").pop() || "").toLowerCase();
        const picture = ["png", "jpg", "jpeg", "gif", "webp"].includes(ext);
        const text = ["txt", "md", "ts", "js", "css", "go", "json", "py", "html", "svelte"].includes(ext);
        const blob = (i + 1).toString(16).padStart(64, "a");
        if (picture || text) {
          const mime = picture ? "image/" + (ext === "jpg" ? "jpeg" : ext) : "text/plain; charset=utf-8";
          const kind = picture ? ("picture" as const) : ("text" as const);
          return { path: p, name, size: 1024, mime, kind, ref: { blob, name, size: 1024, content_type: mime, kind }, preview: picture ? "/icon.png" : undefined };
        }
        const mention = /[\s"]/.test(p) ? `@"${p.replace(/"/g, "")}"` : "@" + p.replace(/\\/g, "/");
        return { path: p, name, size: 1024, mime: "application/octet-stream", kind: "file" as const, ref: { blob: "", name, size: 0, content_type: "", kind: "file" as const }, mention };
      });
    },
    async captureScreen() {
      // As if a part of the screen was chosen in Windows' snipping.
      const blob = "c".repeat(64);
      const name = "capture.png";
      const ref = { blob, name, size: 48213, content_type: "image/png", kind: "picture" as const };
      return { path: "C:\\mock\\attach\\" + name, name, size: 48213, mime: "image/png", kind: "picture" as const, ref, preview: "/icon.png" };
    },
    async clipboardPicture() {
      // As if a 1280×800 picture was on the clipboard.
      const blob = "d".repeat(64);
      const name = "pasted.png";
      const ref = { blob, name, size: 96210, content_type: "image/png", kind: "picture" as const };
      return { path: "C:\\mock\\attach\\" + name, name, size: 96210, mime: "image/png", kind: "picture" as const, ref, preview: "/icon.png" };
    },
    ...mockSetup(),
    ...mockSkills(),
    async attachData(name, mime) {
      return { path: "C:\\mock\\attach\\" + name, name, size: 2048, mime, kind: mime.startsWith("image/") ? ("picture" as const) : ("text" as const), ref: { blob: "0".repeat(64), name, size: 2048, content_type: mime, kind: mime.startsWith("image/") ? ("picture" as const) : ("text" as const) } };
    },
    on<E extends keyof BackendEvents>(event: E, f: (payload: BackendEvents[E]) => void) {
      let set = listeners.get(event);
      if (!set) listeners.set(event, (set = new Set()));
      set.add(f as Listener);
      return () => set!.delete(f as Listener);
    },
  };
  return b;
}
