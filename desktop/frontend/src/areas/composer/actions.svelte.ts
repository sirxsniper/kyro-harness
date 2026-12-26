// Running a slash command from the message box, the slash menu or the
// palette: the engine's own (run_command), or the window's form of it (a
// view, the Options or Context popover, the box's goal or side-question
// mode, desktop.copy, quitting). One function, so the three places agree.

import type { CommandAckEvent } from "../../lib/contract";
import { itemOf } from "../../lib/session/reduce";
import type { Session } from "../../lib/session/store.svelte";
import { claimPrompt, openCodeMap, popoverAsking } from "../prompts";
import type { Cmd } from "./commands";
import { draftOf, focusBox } from "./draft.svelte";
import { host, type View } from "./host.svelte";

export type Popover = "options" | "attach" | "context" | "history";

/** Answers a picker the engine opened for the window (a /settings row's,
 * a model load's) with the option whose label `want` matches, so a switch
 * in a popover is one click. When the picker or the option is not found,
 * the picker stays for the user (the prompts area shows it). */
export async function answerPicker(session: Session, promptId: string | undefined, want: RegExp): Promise<boolean> {
  if (!promptId) return false;
  // the popover answers it: the conversation leaves the box out
  claimPrompt(promptId);
  for (let i = 0; i < 10; i++) {
    const it = itemOf(session.t, promptId);
    if (it) {
      const opts = (it.fields as { options?: { id: string; label: string; disabled?: boolean }[] }).options ?? [];
      const o = opts.find((x) => !x.disabled && want.test(x.label));
      if (!o) return false;
      const ack = await session.send({ type: "answer", request_id: promptId, option_id: o.id });
      return ack.status !== "refused";
    }
    await new Promise((r) => setTimeout(r, 30));
  }
  return false;
}

/** Changes a /settings row the window shows as a switch or a select:
 * opens the row's own picker and answers it with the matching option. */
export async function setSetting(session: Session, key: string, want: RegExp): Promise<CommandAckEvent> {
  return await popoverAsking(session.id, async () => {
    const ack = await session.send({ type: "desktop.setting", name: key });
    if (ack.status === "prompt" && (await answerPicker(session, ack.prompt_id, want))) await closeSettingsList(session, ack.prompt_id);
    return ack;
  });
}

/** After a /settings row's picker is answered the engine goes back to its
 * list of every setting, as the terminal does: closed here as Settings
 * closes it, so it never docks over the composer. Waits for it up to 1.5 s
 * (only while a change is being made). */
async function closeSettingsList(session: Session, answered?: string): Promise<void> {
  for (let i = 0; i < 50; i++) {
    const p = session.prompt;
    if (p && p.id !== answered) {
      if (p.kind === "picker" && (p.fields as { title?: string }).title === "Settings") {
        claimPrompt(p.id);
        await session.send({ type: "answer", request_id: p.id, dismiss: true });
      }
      return;
    }
    await new Promise((r) => setTimeout(r, 30));
  }
}

/** The /settings rows (desktop.settings), by key. */
export async function settingValues(session: Session): Promise<Record<string, string>> {
  try {
    const ack = await session.send({ type: "desktop.settings" });
    const groups = (ack.result as { groups?: { rows: { key: string; value: string }[] }[] } | undefined)?.groups ?? [];
    return Object.fromEntries(groups.flatMap((g) => g.rows.map((r) => [r.key, r.value])));
  } catch {
    return {};
  }
}

/** Says a command's refusal or its lines in the box's own line. */
function tell(session: Session, ack: CommandAckEvent | undefined): void {
  if (!ack) return;
  const d = draftOf(session.id);
  if (ack.status === "refused") d.note = { text: ack.message || "Kyro could not do that.", level: "warn" };
  else if (ack.lines?.length && ack.what !== "ran") {
    const last = ack.lines[ack.lines.length - 1];
    d.note = { text: last.text, level: last.level === "error" ? "error" : last.level === "warn" ? "warn" : "info" };
  }
}

/** Runs a command as the window runs it. Resolves with the engine's result
 * when the engine ran it. */
export async function runCommand(session: Session, cmd: Cmd, args = ""): Promise<CommandAckEvent | undefined> {
  const d = draftOf(session.id);
  d.note = undefined;
  // /repomap: the code map in its drawer (the prompts area runs it there)
  if (cmd.name === "repomap") {
    openCodeMap(session.id, args);
    return;
  }
  // /mcp, /skills, /hooks, /plugins, /connect: the Settings section that
  // shows the same; their verbs ("/mcp off github") go to the engine
  if (cmd.settings && (!args || args.toLowerCase() === "list")) {
    host.open("settings", cmd.settings);
    return;
  }
  switch (cmd.how) {
    case "view":
      // /jobs stop 3, stop all, stop bench: the engine stops it
      if (cmd.name === "jobs" && /^stop\b/i.test(args.trim())) break;
      host.open(cmd.view as View, args);
      return;
    case "quit":
      void host.quit();
      return;
    case "context":
      host.popover = "context";
      return;
    case "options":
      if (!args) {
        host.popover = cmd.name === "model" ? "model" : "options";
        return;
      }
      break;
    case "copy": {
      const ack = await session.send({ type: "desktop.copy", args });
      const text = (ack.result as { text?: string } | undefined)?.text;
      if (ack.status === "refused" || !text) {
        d.note = { text: ack.message || "There is no reply to copy yet.", level: "warn" };
        return ack;
      }
      await host.copy(text);
      return ack;
    }
    case "composer":
      if (!args) {
        if (cmd.name === "goal") d.mode = "goal";
        else if (cmd.name === "btw") d.mode = "side";
        else d.text = `/${cmd.name} `;
        focusBox.n += 1;
        return;
      }
      break;
  }
  try {
    const ack = await session.send({ type: "run_command", name: cmd.name, args: args || undefined });
    tell(session, ack);
    return ack;
  } catch (e) {
    d.note = { text: String((e as Error).message ?? e), level: "error" };
    return;
  }
}
