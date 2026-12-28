// The mock's engine setup outside a session (plugins, MCP servers, the
// setup check, reserved ports, the engine's files), answering as the core's
// program does (cmd/kyro/desktop_setup.go): a first call that would ask on
// the terminal comes back with ask; the same call with yes does it.

import type { Backend, DoctorReport, MCPCheck, SetupResult, UserTheme } from "../../contract";
import { forgetPlugin } from "./skills";

type Setup = Pick<Backend, "plugin" | "mcpServer" | "doctor" | "reservedPorts" | "setReservedPorts" | "openEngineFile" | "themes" | "importTheme" | "saveTheme">;

export function mockSetup(): Setup {
  let ports = ["8080", "8090-8092", "8888", "18080"];
  // themes of the user's own and the plugins' (ui/themes.go)
  let themes: UserTheme[] = [
    { id: "homelab-night", name: "Homelab Night", from: "homelab-kit", dark: { bg: "#101820", "surface-1": "#14202a", accent: "#9ad1a8", cyan: "#9ad1a8" }, light: {} },
  ];
  const slug = (name: string) =>
    name
      .toLowerCase()
      .replace(/[^a-z0-9._]+/g, "-")
      .replace(/^[-._]+|[-._]+$/g, "")
      .slice(0, 64) || "theme";
  const free = (id: string) => {
    let n = 2;
    let at = id;
    while (themes.some((t) => !t.from && t.id === at)) at = `${id}-${n++}`;
    return at;
  };
  const said = (level: string, text: string) => ({ level, text });
  return {
    async plugin(req) {
      switch (req.action) {
        case "add": {
          const name = (req.source || "plugin").split(/[\\/]/).pop()!.replace(/\.git$/, "") || "plugin";
          if (!req.yes) {
            return {
              done: false,
              lines: [
                said("dim", "Fetching " + req.source + " …"),
                said("text", name + " 1.2.0"),
                said("text", "Changelog entries in the house style."),
                said("text", "from " + req.source),
                said("text", "Skills (1)"),
                said("text", "  changelog-entry        Write a changelog entry. Use when asked for one."),
                said("text", "Hooks (1)  run commands on this computer"),
                said("text", '  post_tool edit|write_file: "$KYRO_PLUGIN_DIR/scripts/check.sh"'),
              ],
              ask: {
                title: "Install the plugin " + name + "?",
                detail: "Its hooks and MCP servers run programs on this computer with your permissions,\nwhenever Kyro starts or uses a tool. Install it only if you trust where it came from.",
                options: ["Yes, install it", "No"],
              },
            } satisfies SetupResult;
          }
          return { done: true, reload: true, lines: [said("ok", `Installed ${name}. Kyro loads it when it next starts; /plugins shows it.`)] };
        }
        case "update":
          return { done: true, reload: true, lines: [said("ok", (req.name || "git-tools") + " is up to date.")] };
        case "remove":
          if (!req.yes) {
            return { done: false, lines: [], ask: { title: "Remove the plugin " + req.name + "?", detail: "Its folder is deleted.", options: ["Yes, remove it", "No"] } };
          }
          forgetPlugin(req.name ?? "");
          return { done: true, reload: true, lines: [said("ok", `Removed ${req.name}. Kyro stops loading it at the next start.`)] };
        default:
          return { done: true, reload: true, lines: [said("ok", `Plugin ${req.name} turned ${req.action === "enable" ? "on" : "off"}; this applies from the next start.`)] };
      }
    },
    async mcpServer(req) {
      switch (req.action) {
        case "add": {
          const key = Object.entries(req.env ?? {}).find(([k]) => /key|token|secret/i.test(k));
          if (!req.yes) {
            return {
              done: false,
              lines: [said("text", `"${req.name}": {`), said("text", req.url ? `  "url": "${req.url}"` : `  "command": "${req.command}",\n  "args": ${JSON.stringify(req.args ?? [])}`), said("text", "}")],
              ask: key
                ? {
                    title: `Add the MCP server ${req.name}?`,
                    detail: `Kyro runs this command on this computer with your permissions whenever it starts.\nA key is written out in it. Kyro can save \${${key[0]}} in its place and read it from your environment.`,
                    options: [`Yes, with \${${key[0]}} in the key's place`, "Yes, with the key in the file", "No"],
                  }
                : { title: `Add the MCP server ${req.name}?`, detail: "Kyro runs this command on this computer with your permissions whenever it starts.", options: ["Yes, add it", "No"] },
            };
          }
          return { done: true, reload: true, lines: [said("ok", `Added ${req.name} to your settings.`), said("dim", "Check tries it. An open session loads it with /reload, else the next start does.")] };
        }
        case "remove":
          return { done: true, reload: true, lines: [said("ok", `Removed ${req.name}. An open session drops it with /reload.`)] };
        default: {
          const servers: MCPCheck[] = [
            { name: "github", from: "yours", transport: "http", target: "https://api.githubcopilot.com/mcp/", state: "connected", tookMs: 412, tools: ["github__search_code", "github__get_file", "github__list_prs"] },
            { name: "searxng", from: "yours", transport: "http", target: "http://10.11.11.20:8888/mcp", state: "failed", tools: [], why: "connection refused" },
            { name: "postgres", from: "project", transport: "stdio", target: "npx -y @modelcontextprotocol/server-postgres", state: "off", tools: [] },
          ];
          return { done: true, lines: [], servers: req.name ? servers.filter((s) => s.name === req.name) : servers };
        }
      }
    },
    async doctor(): Promise<DoctorReport> {
      return {
        lines: [
          { group: "Kyro Desktop", label: "Engine 0.1.80", detail: "C:\\Users\\you\\AppData\\Local\\Programs\\Kyro Desktop\\kyro-desktop-core.exe", level: "ok" },
          { group: "Kyro Desktop", label: "Shell", detail: "PowerShell 7.5", level: "ok" },
          { group: "Servers", label: "Kyro", detail: "https://kyro.skynest.uk/v1 · signed in as Daniel (owner) · 38 ms", level: "ok" },
          { group: "Servers", label: "llama.cpp", detail: "http://127.0.0.1:8081/v1 · no key · 2 ms", level: "ok" },
          { group: "This folder", label: "Instructions", detail: "KYRO.md", level: "ok" },
          { group: "Tools", label: "Keys", detail: "kept in Windows Credential Manager", level: "ok" },
          { group: "Tools", label: "Sandbox", detail: "not enforced on Windows yet", level: "warn" },
          { group: "Tools", label: "git", detail: "found: snapshots and /undo work", level: "ok" },
          { group: "Tools", label: "ripgrep", detail: "found: fast search", level: "ok" },
          { group: "Tools", label: "Browser for screenshots", detail: "Microsoft Edge", level: "ok" },
        ],
      };
    },
    async reservedPorts() {
      return ports;
    },
    async setReservedPorts(next) {
      const bad = next.find((p) => !/^\s*\d{1,5}(\s*-\s*\d{1,5})?\s*$/.test(p));
      if (bad) throw new Error(`${bad} is not a port or a range such as 8090-8092`);
      ports = [...new Set(next.map((p) => p.replace(/\s+/g, "")))];
      return ports;
    },
    async openEngineFile(req) {
      const home = "C:\\Users\\you\\AppData\\Roaming\\Kyro Desktop";
      const at: Record<string, string> = {
        instructions: home + "\\KYRO.md",
        project_instructions: (req.folder || "D:\\Projects\\kyro-console") + "\\KYRO.md",
        settings: home + "\\settings.json",
        project_settings: (req.folder || "D:\\Projects\\kyro-console") + "\\.kyro\\settings.json",
        memory: "C:\\Users\\you\\.kyro\\memory", // memory's folder (Kyro Code's when shared), made first
        home,
      };
      return at[req.which] ?? home;
    },
    async themes() {
      return themes.map((t) => ({ ...t, dark: { ...t.dark }, light: { ...t.light } }));
    },
    async importTheme(path) {
      const name = (path.split(/[\\/]/).pop() ?? "theme").replace(/\.json$/i, "");
      const t: UserTheme = { id: free(slug(name)), name, dark: { bg: "#1b1410", accent: "#f4a460", cyan: "#f4a460" }, light: { accent: "#a0522d", cyan: "#a0522d" } };
      themes = [...themes.filter((x) => !x.from), t, ...themes.filter((x) => x.from)];
      return t;
    },
    async saveTheme(t) {
      if (!t.name.trim()) throw new Error("give the theme a name");
      const id = !t.id || t.from ? free(slug(t.name)) : t.id;
      const saved: UserTheme = { id, name: t.name.trim(), description: t.description, dark: { ...t.dark }, light: { ...t.light } };
      themes = [...themes.filter((x) => !x.from && x.id !== id), saved, ...themes.filter((x) => x.from)];
      return saved;
    },
  };
}
