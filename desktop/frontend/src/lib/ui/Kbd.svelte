<script lang="ts">
  // A keycap: "Ctrl+Shift+P" reads "Ctrl Shift P", arrows as glyphs; on a
  // Mac "⇧⌘P", as its menus write it (Cmd answers for Ctrl: keys.ts).
  let { keys, class: cls = "" }: { keys: string; class?: string } = $props();
  const shown = $derived(formatKeys(keys));
</script>

<script lang="ts" module>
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
    ["Alt", "⌥"],
    ["Shift", "⇧"],
    ["Ctrl", "⌘"],
  ];
  const macNames: Record<string, string> = { ...names, Enter: "↩", Backspace: "⌫", Delete: "⌦", Tab: "⇥" };

  /** The window is a Mac's (its WebKit says so). */
  export function onMac(): boolean {
    return typeof navigator !== "undefined" && /Macintosh|Mac OS X/.test(navigator.userAgent);
  }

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
</script>

<kbd class={cls}>{shown}</kbd>
