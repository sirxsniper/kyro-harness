<script lang="ts">
  // The pictures view, loaded when first shown (a dynamic import keeps it out
  // of the first screen's bundle); its props are pictures/PicturesView.svelte's.
  import type { ComponentProps } from "svelte";
  import type Impl from "./pictures/PicturesView.svelte";

  let props: ComponentProps<typeof Impl> = $props();
</script>

{#await import("./pictures/PicturesView.svelte") then m}
  <!-- A view starts afresh for another session. -->
  {#key props.session?.id}
    <m.default {...props} />
  {/key}
{/await}
