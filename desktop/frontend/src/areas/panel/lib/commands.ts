// Sending a session the panel's commands, with what a refusal says shown
// where the user acted (a toast in the view).

import type { CommandAckEvent, DesktopResults } from "../../../lib/contract";
import type { CommandWithoutId, Session } from "../../../lib/session/store.svelte";
import type { Toasts } from "./host.svelte";

/** Sends cmd; a refusal (or a failure to reach the session) is shown and gives undefined. */
export async function send(session: Session, cmd: CommandWithoutId, toasts?: Toasts): Promise<CommandAckEvent | undefined> {
  try {
    const ack = await session.send(cmd);
    if (ack.status === "refused") {
      toasts?.show({ title: ack.message || "Kyro refused that.", level: "warn" });
      return undefined;
    }
    return ack;
  } catch (e) {
    toasts?.show({ title: "The session did not take it", body: String(e), level: "error" });
    return undefined;
  }
}

/** Runs a slash command (without its /). */
export function runCommand(session: Session, name: string, args?: string, toasts?: Toasts): Promise<CommandAckEvent | undefined> {
  return send(session, { type: "run_command", name, args }, toasts);
}

/** A desktop.* command's result. */
export async function desktop<K extends keyof DesktopResults>(
  session: Session,
  cmd: Extract<CommandWithoutId, { type: K }>,
  toasts?: Toasts,
): Promise<DesktopResults[K] | undefined> {
  const ack = await send(session, cmd, toasts);
  return ack?.result as DesktopResults[K] | undefined;
}

/** Stops one background job or agent (job3, run2, bg4). */
export function stopTarget(session: Session, target: string, toasts?: Toasts): Promise<CommandAckEvent | undefined> {
  return send(session, { type: "stop", target }, toasts);
}
