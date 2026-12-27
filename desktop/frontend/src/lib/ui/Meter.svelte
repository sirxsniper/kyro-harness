<script lang="ts">
  // The status bar's context meter (design spec 4): 64×6, the used share in
  // the ramp's colour, the compaction tick and the reserve after it.
  import { contextColor } from "./context";
  import { look } from "./theme.svelte";

  let { used = 0, max = 0, compactAt = 0, width = 64 }: { used?: number; max?: number; compactAt?: number; width?: number } = $props();
  const share = $derived(max > 0 ? Math.min(1, used / max) : 0);
  const p = $derived(compactAt > 0 ? used / compactAt : share);
  const tickAt = $derived(compactAt > 0 && max > 0 ? Math.min(1, compactAt / max) : -1);
</script>

<span class="meter" style="width: {width}px" aria-hidden="true">
  <span class="fill" style="width: {share * 100}%; background: {contextColor(p, look.resolved)}"></span>
  {#if tickAt >= 0}
    <span class="tick" style="left: {tickAt * 100}%"></span>
    <span class="reserve" style="left: calc({tickAt * 100}% + 1.5px)"></span>
  {/if}
</span>

<style>
  .meter {
    display: inline-flex;
    height: 6px;
    border-radius: 3px;
    background: var(--track);
    overflow: hidden;
    position: relative;
    flex: none;
  }
  .fill {
    display: block;
    height: 100%;
  }
  .tick {
    position: absolute;
    top: -1px;
    width: 1.5px;
    height: 8px;
    background: var(--text);
  }
  .reserve {
    position: absolute;
    right: 0;
    top: 0;
    bottom: 0;
    background: var(--reserve);
  }
</style>
