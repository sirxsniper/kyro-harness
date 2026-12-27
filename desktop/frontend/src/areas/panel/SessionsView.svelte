<script lang="ts">
  // The sessions view, loaded when first shown (a dynamic import keeps it out
  // of the first screen's bundle); its props are sessions/SessionsView.svelte's.
  import type { ComponentProps } from "svelte";
  import type Impl from "./sessions/SessionsView.svelte";

  let props: ComponentProps<typeof Impl> = $props();
</script>

{#await import("./sessions/SessionsView.svelte") then m}
  <m.default {...props} />
{/await}
