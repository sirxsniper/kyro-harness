<script lang="ts">
  // A keycap: "Ctrl+Shift+P" reads "Ctrl Shift P", arrows as glyphs; on a
  // Mac "⇧⌘P", as its menus write it (Cmd answers for Ctrl and the Control
  // key is "Control", ⌃: lib/ui/keyname.ts).
  let { keys, class: cls = "" }: { keys: string; class?: string } = $props();
  const shown = $derived(formatKeys(keys));
</script>

<script lang="ts" module>
  import { formatKeys, onMac } from "./keyname";

  export { formatKeys, onMac };
</script>

<kbd class={cls}>{shown}</kbd>
