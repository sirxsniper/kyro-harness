// The prompts area: everything Kyro asks and everything the window says
// outside the conversation's flow (design boards Permission, Plan, Goal,
// Dialogs, FirstRun's trust question).
//
// The shell mounts:
//   <PromptHost session={s} />  where the message box is, for the session on
//                               screen: the open prompt as a docked card (hide
//                               the composer while docksCard(s) is true), or
//                               the trust and fork questions as dialogs
//   <DialogHost />  once: the window's dialogs, kd:window's "Quit anyway?",
//                   kd:open (notification clicks, second launches, /worktree)
//   <ToastHost />   once: in-app toasts, kd:alert for a session not on screen
//
// The conversation draws these items with the area's components:
//   notice → NoticeLine · document → DocumentCard · goal → GoalMetCard ·
//   a resolved permission/question/field/picker → ResolvedPrompt
// The right panel may mount GoalPanel; the title bar TitleState.
//
// Others call: toast(), confirmDialog(), asks.replaceGoal() and the other
// questions in the design's words, askQuit(), openBackgroundTask(),
// openCodeMap(), claimPrompt() (a prompt another area draws itself),
// takeHeld() (text typed while a card held, for the message box).

import "./prompts.css";
import type { Item } from "../../lib/contract";
import type { Session } from "../../lib/session/store.svelte";
import { claimed } from "./held.svelte";
import { pickerKind } from "./logic";
export { trustDeclined } from "./logic";

export { default as PromptHost } from "./PromptHost.svelte";
export { default as DialogHost } from "./DialogHost.svelte";
export { default as ToastHost } from "./ToastHost.svelte";
export { default as NoticeLine } from "./items/NoticeLine.svelte";
export { default as DocumentCard } from "./items/DocumentCard.svelte";
export { default as GoalMetCard } from "./items/GoalMetCard.svelte";
export { default as GoalPanel } from "./items/GoalPanel.svelte";
export { default as ResolvedPrompt } from "./items/ResolvedPrompt.svelte";
export { default as TitleState } from "./items/TitleState.svelte";

export { toast, closeToast, type Toast, type ToastLevel, type ToastAction } from "./toasts.svelte";
export { confirmDialog, asks, askQuit, openBackgroundTask, openCodeMap, type ConfirmOptions, type ConfirmButton } from "./dialogs.svelte";
export { claimPrompt, drawnElsewhere, popoverAsking, takeHeld } from "./held.svelte";
export { configurePrompts, routeOpen } from "./app";
export { titleWords } from "./logic";

/** The prompt host docks a card for this session now (the composer gives
 * it its place): an open prompt no other area draws, not a dialog. */
export function docksCard(s: Session | undefined): boolean {
  const p = s?.prompt as Item | undefined;
  if (!p || claimed.has(p.id)) return false;
  return p.kind !== "picker" || pickerKind((p as Item<"picker">).fields) === "picker";
}
