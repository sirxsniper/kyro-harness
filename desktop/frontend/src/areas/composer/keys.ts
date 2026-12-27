// The window's keys as the composer reads them: an action's keys are the
// user's (prefs.keys) or DefaultKeys; a key event matches when its
// modifiers and key are the same. "Escape Escape" (a chord of two) is
// matched by the composer itself.

import { DefaultKeys } from "../../lib/contract";

/** "Ctrl+Shift+P" for a key event (the key named as KeyboardEvent.key,
 * a letter upper-cased). */
export function keyName(e: KeyboardEvent): string {
  const parts: string[] = [];
  if (e.ctrlKey || e.metaKey) parts.push("Ctrl");
  if (e.altKey) parts.push("Alt");
  if (e.shiftKey) parts.push("Shift");
  let k = e.key;
  if (k === " ") k = "Space";
  else if (k.length === 1) k = k.toUpperCase();
  if (k !== "Control" && k !== "Shift" && k !== "Alt" && k !== "Meta") parts.push(k);
  return parts.join("+");
}

function norm(keys: string): string {
  return keys
    .split("+")
    .map((p) => (p.length === 1 ? p.toUpperCase() : p))
    .join("+");
}

/** The keys of an action, the user's first. */
export function keysOf(action: string, user?: Record<string, string>): string {
  return user?.[action] || DefaultKeys[action] || "";
}

/** Whether a key event is an action's key (a chord such as "Escape
 * Escape" never matches one event). */
export function matches(e: KeyboardEvent, action: string, user?: Record<string, string>): boolean {
  const want = keysOf(action, user);
  if (!want || want.includes(" ")) return false;
  return norm(want) === keyName(e);
}

/** "Ctrl+Shift+P" as a keycap shows it: "Ctrl Shift P". */
export function keycap(keys: string): string {
  return keys
    .replace(/\+/g, " ")
    .replace("ArrowUp", "↑")
    .replace("ArrowDown", "↓")
    .replace("Escape", "Esc");
}
