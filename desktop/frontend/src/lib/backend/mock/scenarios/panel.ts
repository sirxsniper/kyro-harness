// Mock scenarios of F3 (right panel, work view, changes, pictures, sessions): that agent's own file
// (docs/desktop/PLAN.md). Add scenarios here and to the list below; the
// registry (index.ts) already includes this list.

import type { Scenario } from "../core";
import { panelPickerScenario, panelWorkScenario } from "../../../../areas/panel/dev/fixture";

// "work" in a mock session fills it with work; /rewind and /fork open pickers.
export const panelScenarios: Scenario[] = [panelWorkScenario, panelPickerScenario];
