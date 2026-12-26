// The first run's steps (spec 8k, FirstRun board) and which one an engine
// prompt belongs to. The engine asks its first steps in the session, as
// the terminal does (trust, connect, sign in, model, first mode): the
// wizard draws each where the stepper says.

import type { Item } from "../../../lib/contract";

export type StepId = "welcome" | "project" | "connect" | "signin" | "model" | "mode";

/** Connect comes right after the welcome, as the board has it (the Welcome
 * page is where the way to connect is chosen). The engine needs the folder
 * (and its trust) before it connects, so the project comes next and the
 * engine's own connect pages (a provider, an address, a key) follow it:
 * Connect is the current step again then, with the project done. */
export const steps: { id: StepId; label: string }[] = [
  { id: "welcome", label: "Welcome" },
  { id: "connect", label: "Connect a server" },
  { id: "project", label: "Open a project" },
  { id: "signin", label: "Sign in" },
  { id: "model", label: "Choose a model" },
  { id: "mode", label: "How much to ask" },
];

/** The step an engine prompt is part of. */
export function stepOf(p: Item | undefined): StepId | undefined {
  if (!p) return undefined;
  const f = p.fields as { title?: string; label?: string; text?: string };
  const t = (f.title ?? f.label ?? f.text ?? "").trim();
  if (/^Do you trust the files/i.test(t)) return "project";
  // The sign-in's own pages: the code box, then "Signed in as …, 1 model. Name this server".
  if (/^Sign in to your Kyro console/i.test(t) || /^Signed in as /i.test(t)) return "signin";
  if (/^How much should Kyro ask/i.test(t)) return "mode";
  if (/^(Choose a model|Which model)/i.test(t) || /^Load .+\?/i.test(t)) return "model";
  return "connect";
}

/** The connect picker's rows, as the Welcome page offers them (onboard.go
 * connectPicker): what each is called there, and its icon. */
export const connectChoices: { match: RegExp; icon: "tile" | "server" | "cloud" | "globe"; title?: string }[] = [
  { match: /on this computer$/i, icon: "server" },
  { match: /^Kyro$/i, icon: "tile" },
  { match: /^A cloud provider$/i, icon: "cloud" },
  { match: /^An open-source server$/i, icon: "server" },
  { match: /./, icon: "globe" },
];

export function choiceIcon(label: string): "tile" | "server" | "cloud" | "globe" {
  return connectChoices.find((c) => c.match.test(label))?.icon ?? "globe";
}
