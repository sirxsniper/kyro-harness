// Mock scenarios of F4 (settings, first run, connect, remote, notifications): that agent's own file
// (docs/desktop/PLAN.md). Add scenarios here and to the list below; the
// registry (index.ts) already includes this list.

import type { Scenario } from "../core";
import { mockLook, type MockLook } from "../skills";

/** "skills state <full|empty|slow|error>", "memory state <…>": what Settings › Skills or Memory reads next (everything,
 * nothing, an answer that never comes, a failure). Reopen Settings to see it. */
const sectionLook: Scenario = ({ core, cmd }) => {
  if (cmd.type !== "send_message") return false;
  const m = /^(skills|memory) state (full|empty|slow|error)$/.exec(cmd.text.trim().toLowerCase());
  if (!m) return false;
  core.ack(cmd, { status: "accepted", what: "started" });
  mockLook[m[1] as "skills" | "memory"] = m[2] as MockLook;
  core.add("notice", { text: `Settings › ${m[1] === "skills" ? "Skills" : "Memory"} now reads: ${m[2]}.`, level: "info" });
  return true;
};

export const settingsScenarios: Scenario[] = [sectionLook];
