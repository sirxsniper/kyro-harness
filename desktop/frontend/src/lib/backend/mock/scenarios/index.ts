// Every scenario, in the order a mock core tries them: each area's own file
// first (so an area can take over a message or command it shows), then the
// base scenarios. Nobody needs to edit this file to add a scenario: add it
// to your area's list.

import type { Scenario } from "../core";
import { cloudScenario } from "./cloud";
import { commands } from "./commands";
import { composerScenarios } from "./composer";
import { conversation, gallery, prompts } from "./conversation";
import { paletteScenarios } from "./palette";
import { panelScenarios } from "./panel";
import { promptScenarios } from "../../../../areas/prompts/mock";
import { settingsScenarios } from "./settings";
import { shellScenarios } from "./shell";

export function allScenarios(): Scenario[] {
  return [
    cloudScenario,
    ...shellScenarios,
    ...composerScenarios,
    ...panelScenarios,
    ...promptScenarios,
    ...settingsScenarios,
    ...paletteScenarios,
    prompts,
    gallery,
    commands,
    conversation,
  ];
}
