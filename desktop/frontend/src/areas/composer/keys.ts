// The window's keys as the composer reads them: an action's keys are the
// user's (prefs.keys) or DefaultKeys; a key event matches when its
// modifiers and key are the same. "Escape Escape" (a chord of two) is
// matched by the composer itself.

import { DefaultKeys } from "../../lib/contract";
import { formatKeys, keyName, onMac } from "../../lib/ui/keyname";

/** "Ctrl+Shift+P" for a key event (lib/ui/keyname.ts: on a Mac, Cmd
 * answers for Ctrl and Control is its own key). */
export { keyName };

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

/** "Ctrl+Shift+P" as a keycap shows it: "Ctrl Shift P"; on a Mac "⇧⌘P",
 * as Kbd shows it. */
export function keycap(keys: string, mac = onMac()): string {
  if (mac) return formatKeys(keys, true);
  return keys
    .replace(/\+/g, " ")
    .replace("ArrowUp", "↑")
    .replace("ArrowDown", "↓")
    .replace("Escape", "Esc");
}
