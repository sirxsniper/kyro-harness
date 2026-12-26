<script lang="ts">
  // A keycap: "Ctrl+Shift+P" reads "Ctrl Shift P", arrows as glyphs.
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

  export function formatKeys(keys: string): string {
    return keys
      .split(" ")
      .map((chord) => chord.split("+").map((k) => names[k] ?? k).join(" "))
      .join(" ");
  }
</script>

<kbd class={cls}>{shown}</kbd>
