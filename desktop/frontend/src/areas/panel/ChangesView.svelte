<script lang="ts">
  // The changes view, loaded when first shown (a dynamic import keeps it out
  // of the first screen's bundle); its props are changes/ChangesView.svelte's.
  import type { ComponentProps } from "svelte";
  import type Impl from "./changes/ChangesView.svelte";

  let props: ComponentProps<typeof Impl> = $props();
</script>

{#await import("./changes/ChangesView.svelte") then m}
  <!-- A view starts afresh for another session. -->
  {#key props.session?.id}
    <m.default {...props} />
  {/key}
{/await}
