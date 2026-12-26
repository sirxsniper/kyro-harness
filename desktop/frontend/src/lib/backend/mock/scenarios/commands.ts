// Scenarios of slash commands and the desktop's own commands: /settings as
// its picker, /help as printed text, desktop.* with their results.

import type { Scenario } from "../core";

export const commands: Scenario = async ({ core, cmd }) => {
  if (cmd.type === "run_command") {
    switch (cmd.name) {
      case "settings":
      case "config":
        core.add("picker", {
          title: "Settings",
          options: [
            { id: "i0", label: "Model", description: "Kyro/flash-next", group: "Model" },
            { id: "i1", label: "Reasoning effort", description: "high", group: "Model" },
            { id: "i2", label: "Default mode", description: "Ask", group: "Behaviour" },
            { id: "i3", label: "Alerts", description: "bell and notification", group: "Behaviour" },
            { id: "i4", label: "Servers and keys", description: "2 servers", group: "Connections" },
            { id: "i5", label: "MCP servers", description: "1 connected · turn on or off, reconnect, sign in", group: "Connections" },
            { id: "i6", label: "Permission rules", description: "3 yours · 1 this project", group: "Safety" },
          ],
          selected: "i0",
        });
        core.ack(cmd, { status: "prompt", what: "ran", prompt_id: "p" });
        return true;
      default:
        core.add("command_output", { text: `/${cmd.name}${cmd.args ? " " + cmd.args : ""}: (the mock prints this)` });
        core.ack(cmd, { status: "accepted", what: "ran" });
        return true;
    }
  }
  if (cmd.type.startsWith("desktop.")) {
    let result: unknown = {};
    switch (cmd.type) {
      case "desktop.changes":
        result = { scope: cmd.args ?? "turn", files: [{ path: "web/settings.css", added: 42, removed: 6, binary: false, diff: "@@ -14,2 +14,3 @@\n .settings { padding: 24px; }\n-.settings { background: #fff; }\n+.settings { background: var(--surface); }" }] };
        break;
      case "desktop.pictures":
        result = { pictures: [] };
        break;
      case "desktop.copy":
        result = { text: "Done: the toggle is under Appearance." };
        break;
      case "desktop.settings":
        result = { groups: [{ name: "Model", rows: [{ key: "model", label: "Model", value: "Kyro/flash-next" }] }] };
        break;
      case "desktop.context":
        result = { rows: [{ label: "System", tokens: 12000 }, { label: "Tools", tokens: 9000 }, { label: "Conversation", tokens: 76000 }], used: 97000, max: 262144, compact_at: 235929 };
        break;
    }
    core.ack(cmd, { status: "accepted", what: "done", result });
    return true;
  }
  return false;
};
