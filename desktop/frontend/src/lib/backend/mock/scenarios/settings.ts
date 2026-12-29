// Mock scenarios of F4 (settings, first run, connect, remote, notifications): that agent's own file
// (docs/desktop/PLAN.md). Add scenarios here and to the list below; the
// registry (index.ts) already includes this list.

import type { Scenario } from "../core";
import { manyMemory, mockLook, type MockLook } from "../skills";

/** "skills state <full|empty|slow|error>", "memory state <…|many>": what Settings › Skills or Memory reads next (everything,
 * nothing, an answer that never comes, a failure; many: memory at the design's most, 2,000 notes and 200 machines). Reopen
 * Settings to see it. */
const sectionLook: Scenario = ({ core, cmd }) => {
  if (cmd.type !== "send_message") return false;
  const m = /^(skills|memory) state (full|empty|slow|error|many)$/.exec(cmd.text.trim().toLowerCase());
  if (!m || (m[1] === "skills" && m[2] === "many")) return false;
  core.ack(cmd, { status: "accepted", what: "started" });
  if (m[2] === "many") manyMemory();
  mockLook[m[1] as "skills" | "memory"] = (m[2] === "many" ? "full" : m[2]) as MockLook;
  core.add("notice", { text: `Settings › ${m[1] === "skills" ? "Skills" : "Memory"} now reads: ${m[2]}.`, level: "info" });
  return true;
};

export const settingsScenarios: Scenario[] = [sectionLook];
