<script lang="ts">
  // A progress bar (design spec 4): the fill moves by scaleX; indeterminate
  // waits slide a segment; the compaction bar sweeps a light band.
  let {
    value = 0,
    label,
    color = "var(--ok)",
    height = 4,
    indeterminate = false,
    sweep = false,
    brand = false,
  }: {
    value?: number;
    label: string;
    color?: string;
    height?: number;
    indeterminate?: boolean;
    sweep?: boolean;
    brand?: boolean;
  } = $props();
  const v = $derived(Math.max(0, Math.min(1, value || 0)));
</script>

<div
  class="kd-progress"
  role="progressbar"
  aria-label={label}
  aria-valuemin={0}
  aria-valuemax={100}
  aria-valuenow={indeterminate ? undefined : Math.round(v * 100)}
  style="height: {height}px; border-radius: {height / 2}px">
  {#if indeterminate}
    <div class="seg kd-indet" style="background: {color}"></div>
  {:else}
    <div class="fill" style="transform: scaleX({v}); background: {brand ? 'linear-gradient(90deg, var(--brand-a), var(--brand-b))' : color}">
      {#if sweep}<span class="band kd-sweep"></span>{/if}
    </div>
  {/if}
</div>

<style>
  .kd-progress {
    background: var(--track);
    overflow: hidden;
    position: relative;
    width: 100%;
  }
  .fill {
    height: 100%;
    width: 100%;
    transform-origin: left;
    transition: transform 300ms cubic-bezier(0.2, 0.8, 0.2, 1);
    position: relative;
    overflow: hidden;
  }
  .seg {
    position: absolute;
    inset: 0 auto 0 0;
    width: 30%;
  }
  .band {
    position: absolute;
    inset: 0 auto 0 0;
    width: 25%;
    background: linear-gradient(90deg, transparent, rgba(255, 255, 255, 0.45), transparent);
  }
</style>
