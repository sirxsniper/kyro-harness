<script lang="ts">
  // The context ring (design spec 4): the used share of the window as an
  // arc in the ramp's colour, a tick where it compacts. Never animates.
  import { contextColor } from "./context";
  import { look } from "./theme.svelte";

  let { used = 0, max = 0, compactAt = 0, size = 22 }: { used?: number; max?: number; compactAt?: number; size?: number } = $props();

  const C = 50.27;
  const share = $derived(max > 0 ? Math.min(1, used / max) : 0);
  const p = $derived(compactAt > 0 ? used / compactAt : max > 0 ? used / max : 0);
  const color = $derived(contextColor(p, look.resolved));
  const tick = $derived(compactAt > 0 && max > 0 ? (360 * compactAt) / max : -1);
</script>

<svg width={size} height={size} viewBox="0 0 22 22" aria-hidden="true">
  <g transform="rotate(-90 11 11)">
    <circle cx="11" cy="11" r="8" fill="none" stroke="var(--track)" stroke-width="3" />
    {#if share > 0}
      <circle cx="11" cy="11" r="8" fill="none" stroke={color} stroke-width="3" stroke-linecap="round" stroke-dasharray="{C * share} {C}" />
    {/if}
  </g>
  {#if tick >= 0}
    <path d="M11 1.6v3.6" stroke="var(--text)" stroke-width="1.5" transform="rotate({tick} 11 11)" />
  {/if}
</svg>
