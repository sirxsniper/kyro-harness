import { describe, expect, it } from "vitest";
import { formatKeys, keyName, modsOf } from "./keyname";
import { comboOf, showKeys } from "../../areas/settings/sections/keys";
import { keycap } from "../../areas/composer/keys";

// A key press as the browser reports it.
const press = (key: string, code: string, mods: Partial<Record<"ctrlKey" | "altKey" | "shiftKey" | "metaKey", boolean>> = {}) => ({
  key,
  code,
  ctrlKey: false,
  altKey: false,
  shiftKey: false,
  metaKey: false,
  ...mods,
});

describe("one key name on a Mac", () => {
  it("Cmd answers for Ctrl, and the Control key is its own", () => {
    expect(keyName(press("k", "KeyK", { metaKey: true }), true)).toBe("Ctrl+K");
    expect(keyName(press("P", "KeyP", { metaKey: true, shiftKey: true }), true)).toBe("Ctrl+Shift+P");
    // Control E is a text field's end of line in every Cocoa app: never Ctrl+E (the Work view)
    for (const l of "EADHNBFTK") {
      expect(keyName(press(l.toLowerCase(), "Key" + l, { ctrlKey: true }), true)).toBe("Control+" + l);
    }
    expect(modsOf(press("x", "KeyX", { metaKey: true, ctrlKey: true, altKey: true, shiftKey: true }), true)).toEqual(["Ctrl", "Control", "Alt", "Shift"]);
  });

  it("Option's other character is named by the key's place", () => {
    // Option B types "∫", Option 1 "¡": Ctrl+Alt+B (the right panel) still fires
    expect(keyName(press("∫", "KeyB", { metaKey: true, altKey: true }), true)).toBe("Ctrl+Alt+B");
    expect(keyName(press("¡", "Digit1", { altKey: true }), true)).toBe("Alt+1");
    expect(keyName(press("ArrowUp", "ArrowUp", { altKey: true }), true)).toBe("Alt+ArrowUp");
  });

  it("macOS's own keys are never the window's", () => {
    expect(keyName(press("h", "KeyH", { metaKey: true }), true)).toBe("");
    expect(keyName(press("˙", "KeyH", { metaKey: true, altKey: true }), true)).toBe("");
    expect(keyName(press("m", "KeyM", { metaKey: true }), true)).toBe("");
  });

  it("a key Settings records on a Mac is the key that fires", () => {
    const keys = [
      press("j", "KeyJ", { metaKey: true }),
      press("e", "KeyE", { ctrlKey: true }),
      press("∫", "KeyB", { metaKey: true, altKey: true }),
      press("P", "KeyP", { metaKey: true, shiftKey: true }),
      press("!", "Digit1", { metaKey: true, shiftKey: true }),
    ];
    for (const k of keys) expect(comboOf(k, true)).toBe(keyName(k, true));
    expect(comboOf(press("j", "KeyJ", { metaKey: true }), true)).toBe("Ctrl+J");
    expect(comboOf(press("e", "KeyE", { ctrlKey: true }), true)).toBe("Control+E");
  });

  it("keycaps as a Mac's menus write them", () => {
    expect(formatKeys("Control+Alt+Shift+Ctrl+N", true)).toBe("⌃⌥⇧⌘N");
    expect(showKeys("Ctrl+Shift+P", true)).toBe("⇧⌘P");
    expect(showKeys("Control+E", true)).toBe("⌃E");
    expect(keycap("Ctrl+ArrowUp", true)).toBe("⌘↑");
  });
});

describe("Windows and Linux are as before", () => {
  it("Ctrl (and the Windows key) is Ctrl, letters by KeyboardEvent.key", () => {
    expect(keyName(press("k", "KeyK", { ctrlKey: true }), false)).toBe("Ctrl+K");
    expect(keyName(press("k", "KeyK", { metaKey: true }), false)).toBe("Ctrl+K");
    expect(keyName(press("h", "KeyH", { ctrlKey: true }), false)).toBe("Ctrl+H");
    expect(keyName(press("ą", "KeyA", { ctrlKey: true, altKey: true }), false)).toBe("Ctrl+Alt+Ą");
    expect(comboOf(press("j", "KeyJ", { metaKey: true }), false)).toBe("Meta+J");
    expect(showKeys("Ctrl+Shift+P", false)).toBe("Ctrl Shift P");
    expect(keycap("Ctrl+Shift+P", false)).toBe("Ctrl Shift P");
  });
});
