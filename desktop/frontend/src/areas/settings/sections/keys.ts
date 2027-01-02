// The window's key table (prefs.keys over DefaultKeys): the actions as the
// Keyboard section names them, how a key press is written down, how keys
// are shown, and which actions clash.

import { DefaultKeys } from "../../../lib/contract";
import { formatKeys, modsOf, onMac } from "../../../lib/ui/keyname";

export interface KeyAction {
  id: string;
  label: string;
  /** Cannot be changed (Enter sends). */
  fixed?: boolean;
  /** Other keys that do the same, shown as "also". */
  also?: string[];
}

export const keyGroups: { name: string; actions: KeyAction[] }[] = [
  {
    name: "Window and views",
    actions: [
      { id: "palette", label: "Command palette" },
      { id: "commands", label: "Commands" },
      { id: "newSession", label: "New session" },
      { id: "newWindow", label: "New window" },
      { id: "openFolder", label: "Open a folder" },
      { id: "settings", label: "Settings" },
      { id: "options", label: "Options" },
      { id: "attach", label: "Attach" },
      { id: "context", label: "Context" },
      { id: "workView", label: "Work view" },
      { id: "changes", label: "Changes" },
      { id: "sessions", label: "Sessions" },
      { id: "search", label: "Search this conversation" },
      { id: "sidebar", label: "Show or hide the rail" },
      { id: "rightPanel", label: "Show or hide the right panel" },
      { id: "rightTab1", label: "Right panel: Work" },
      { id: "rightTab2", label: "Right panel: Changes" },
      { id: "rightTab3", label: "Right panel: Pictures" },
      { id: "rightTab4", label: "Right panel: Session" },
      { id: "rename", label: "Rename session" },
      { id: "help", label: "Help" },
      { id: "quit", label: "Quit" },
    ],
  },
  {
    name: "Message box and turns",
    actions: [
      { id: "send", label: "Send", fixed: true },
      { id: "newline", label: "New line", also: ["Ctrl+J", "Alt+Enter"] },
      { id: "afterTurn", label: "Send after this turn" },
      { id: "editor", label: "Write in your editor" },
      { id: "thinking", label: "Show thinking" },
      { id: "toolOutput", label: "Tool output" },
      { id: "mode", label: "Cycle the mode" },
      { id: "pastePicture", label: "Paste a picture" },
      { id: "takeBack", label: "Take back" },
      { id: "stop", label: "Stop" },
      { id: "rewind", label: "Rewind" },
      { id: "answerNow", label: "Answer now" },
      { id: "history", label: "Search your messages" },
      { id: "prevMessage", label: "Previous message" },
      { id: "nextMessage", label: "Next message" },
      { id: "undo", label: "Undo in the box" },
      { id: "redo", label: "Redo in the box" },
      { id: "copyLastReply", label: "Copy the last reply" },
    ],
  },
];

const labels = new Map(keyGroups.flatMap((g) => g.actions.map((a) => [a.id, a.label])));

export function keysOf(id: string, overrides: Record<string, string>): string {
  return overrides[id] || DefaultKeys[id] || "";
}

/** The actions besides id that keys are bound to, their "also" keys too
 * (Ctrl J is a new line in the message box, whatever else it is set to). */
export function clashes(id: string, keys: string, overrides: Record<string, string>): string[] {
  const want = keys.toLowerCase();
  const out: string[] = [];
  for (const other of Object.keys(DefaultKeys)) {
    if (other === id) continue;
    if (keysOf(other, overrides).toLowerCase() === want) out.push(labels.get(other) ?? other);
  }
  for (const a of keyGroups.flatMap((g) => g.actions)) {
    if (a.id !== id && a.also?.some((k) => k.toLowerCase() === want) && !out.includes(a.label)) out.push(a.label);
  }
  return out;
}

const codeKeys: Record<string, string> = {
  Comma: ",",
  Period: ".",
  Slash: "/",
  Backslash: "\\",
  Semicolon: ";",
  Quote: "'",
  BracketLeft: "[",
  BracketRight: "]",
  Minus: "-",
  Equal: "=",
  Backquote: "`",
  Space: "Space",
};

/** A key press as the table writes it ("Ctrl+Shift+P"), or "" for a
 * modifier alone. Letters and digits by their place, so Shift does not
 * change them. On a Mac with the modifiers keyName matches (Cmd is "Ctrl",
 * Control its own "Control"), so a key recorded there is a key that fires;
 * elsewhere the Windows key is "Meta". */
export function comboOf(e: Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "altKey" | "shiftKey" | "metaKey">, mac = onMac()): string {
  if (["Control", "Alt", "Shift", "Meta", "AltGraph", "CapsLock"].includes(e.key)) return "";
  let k = e.key;
  if (/^Key[A-Z]$/.test(e.code)) k = e.code.slice(3);
  else if (/^Digit\d$/.test(e.code)) k = e.code.slice(5);
  else if (codeKeys[e.code]) k = codeKeys[e.code];
  else if (k === "Esc") k = "Escape";
  else if (k.length === 1) k = k.toUpperCase();
  const mods = mac ? modsOf(e, true) : [e.ctrlKey && "Ctrl", e.altKey && "Alt", e.shiftKey && "Shift", e.metaKey && "Meta"].filter(Boolean);
  return [...mods, k].join("+");
}

const names: Record<string, string> = {
  ArrowUp: "↑",
  ArrowDown: "↓",
  ArrowLeft: "←",
  ArrowRight: "→",
  Escape: "Esc",
  Meta: "Win",
};

/** Keys as people read them: "Ctrl Shift P", "Alt ↑", "Esc Esc"; on a Mac
 * as its menus write them, "⇧⌘P" (Kbd). */
export function showKeys(keys: string, mac = onMac()): string {
  if (mac) return formatKeys(keys, true);
  return keys
    .split(" ")
    .map((step) =>
      step
        .split("+")
        .map((p) => names[p] ?? p)
        .join(" "),
    )
    .join(" · ")
    .replace(/Esc · Esc/, "Esc Esc");
}
