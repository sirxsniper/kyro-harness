<script lang="ts">
  // The work view, loaded when first shown (a dynamic import keeps it out
  // of the first screen's bundle); its props are work/WorkView.svelte's.
  import type { ComponentProps } from "svelte";
  import type Impl from "./work/WorkView.svelte";

  let props: ComponentProps<typeof Impl> = $props();
</script>

{#await import("./work/WorkView.svelte") then m}
  <!-- A view starts afresh for another session. -->
  {#key props.session?.id}
    <m.default {...props} />
  {/key}
{/await}
