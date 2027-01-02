// One name for a key press, as the window's keys (DefaultKeys, prefs.keys)
// write them: "Ctrl+Shift+P". The shell, the composer and the chat match key
// events with keyName; Settings › Keyboard records them with comboOf, whose
// modifiers are the same (areas/settings/sections/keys.ts).
//
// "Ctrl" is the primary modifier: Ctrl on Windows and Linux, Cmd on a Mac,
// as its menus have it. A Mac's own Control key is "Control", so Control E
// (end of line), Control A, K, D, H, N, B, F and T stay the text field's, as
// in every Cocoa text field, and never one of the window's actions. macOS's
// own keys are never the window's (MAC_SYSTEM). With Option held, a Mac
// types another character (Option B is "∫"): the letter or digit is named by
// its place, as comboOf records it.

/** The window is a Mac's (its WebKit says so). */
export function onMac(): boolean {
  return typeof navigator !== "undefined" && /Macintosh|Mac OS X/.test(navigator.userAgent);
}

/** macOS's own keys on a Mac: Cmd H hides the app, Cmd Option H the
 * others, Cmd M minimises the window. keyName names none of them, so no
 * action takes them and the app menu does. */
export const MAC_SYSTEM: ReadonlySet<string> = new Set(["Ctrl+H", "Ctrl+Alt+H", "Ctrl+M"]);

type Press = Pick<KeyboardEvent, "key" | "ctrlKey" | "altKey" | "shiftKey" | "metaKey"> & { code?: string };

/** The modifiers of a key press, in the table's order. */
export function modsOf(e: Press, mac = onMac()): string[] {
  const out: string[] = [];
  if (mac ? e.metaKey : e.ctrlKey || e.metaKey) out.push("Ctrl");
  if (mac && e.ctrlKey) out.push("Control");
  if (e.altKey) out.push("Alt");
  if (e.shiftKey) out.push("Shift");
  return out;
}

/** "Ctrl+Shift+P" for a key event (the key named as KeyboardEvent.key, a
 * letter upper-cased); "" for macOS's own keys on a Mac. */
export function keyName(e: Press, mac = onMac()): string {
  const parts = modsOf(e, mac);
  let k = e.key;
  const code = e.code ?? "";
  if (mac && /^Key[A-Z]$/.test(code) && !/^[a-z]$/i.test(k)) k = code.slice(3);
  else if (mac && /^Digit\d$/.test(code) && !/^\d$/.test(k)) k = code.slice(5);
  if (k === " ") k = "Space";
  else if (k.length === 1) k = k.toUpperCase();
  if (k !== "Control" && k !== "Shift" && k !== "Alt" && k !== "Meta") parts.push(k);
  const name = parts.join("+");
  return mac && MAC_SYSTEM.has(name) ? "" : name;
}

const names: Record<string, string> = {
  ArrowUp: "↑",
  ArrowDown: "↓",
  ArrowLeft: "←",
  ArrowRight: "→",
  Escape: "Esc",
  " ": "Space",
};

// A Mac's modifier glyphs, in the order its menus put them.
const macMods: [string, string][] = [
  ["Control", "⌃"],
  ["Alt", "⌥"],
  ["Shift", "⇧"],
  ["Ctrl", "⌘"],
];
const macNames: Record<string, string> = { ...names, Enter: "↩", Backspace: "⌫", Delete: "⌦", Tab: "⇥" };

/** Keys as a keycap shows them (Kbd): "Ctrl Shift P"; on a Mac "⇧⌘P". */
export function formatKeys(keys: string, mac = onMac()): string {
  return keys
    .split(" ")
    .map((chord) => {
      const parts = chord.split("+");
      if (!mac) return parts.map((k) => names[k] ?? k).join(" ");
      const key = parts.filter((k) => !macMods.some(([m]) => m === k));
      return macMods.filter(([m]) => parts.includes(m)).map(([, g]) => g).join("") + key.map((k) => macNames[k] ?? k).join("");
    })
    .join(" ");
}
