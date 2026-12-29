// Which of /rewind's or /fork's options is the message the user pressed
// "Rewind to here" or "Fork from here" on. The engine says each option's
// turn (counted from 1, as a user message's own turn says it): the option
// of the message's turn is it when its words fit too. Words alone choose
// only when one option fits them: an older "fix it" is never taken for a
// newer one, nor for "fix it again" (kd-014 review).
import { firstLine } from "./format";
import type { PromptOption } from "../../../lib/contract";

function norm(s: string): string {
  return firstLine(s, 400).replace(/^Before /, "").replace(/…$/, "").trim().toLowerCase();
}

/** How an option's label fits the message: the same first line, a label the engine cut that the message begins with, or loosely (one begins the other). */
function fit(label: string, message: string): "same" | "cut" | "loose" | undefined {
  const have = norm(label);
  const want = norm(message);
  if (!have || !want) return undefined;
  if (have === want) return "same";
  if (label.trimEnd().endsWith("…") && want.startsWith(have)) return "cut";
  if (want.startsWith(have) || have.startsWith(want)) return "loose";
  return undefined;
}

/**
 * The option for the message: `id` the one to choose (undefined: none),
 * `sure` when it can be answered at once, with no one to choose it.
 */
export function messageOption(options: PromptOption[], message?: string, turn?: number): { id?: string; sure: boolean } {
  if (!message) return { sure: false };
  const ofTurn = turn ? options.find((x) => x.turn === turn) : undefined;
  const turnFit = ofTurn ? fit(ofTurn.label, message) : undefined;
  if (ofTurn && (turnFit === "same" || turnFit === "cut")) return { id: ofTurn.id, sure: true };
  const close = options.filter((o) => {
    const f = fit(o.label, message);
    return f === "same" || f === "cut";
  });
  if (close.length === 1) return { id: close[0].id, sure: true };
  if (close.length > 1) return { id: close[0].id, sure: false }; // the same words more than once: the user chooses
  // Only words that begin the same (the message as the window has it may
  // differ from the engine's): its turn's option, or the one such option.
  if (ofTurn && turnFit) return { id: ofTurn.id, sure: true };
  const loose = options.filter((o) => fit(o.label, message) === "loose");
  if (loose.length) return { id: loose[0].id, sure: loose.length === 1 };
  return { sure: false };
}
