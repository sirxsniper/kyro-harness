// Mock scenarios of F3 (right panel, work view, changes, pictures, sessions): that agent's own file
// (docs/desktop/PLAN.md). Add scenarios here and to the list below; the
// registry (index.ts) already includes this list.

import type { Scenario } from "../core";
import { panelPickerScenario, panelWorkScenario } from "../../../../areas/panel/dev/fixture";
import { panelChecklistScenario } from "../../../../areas/panel/dev/checklist";

// "work" in a mock session fills it with work; /rewind and /fork open pickers;
// "checklist", "checklist done" and "checklist plan" show the locked checklist.
export const panelScenarios: Scenario[] = [panelWorkScenario, panelPickerScenario, panelChecklistScenario];
