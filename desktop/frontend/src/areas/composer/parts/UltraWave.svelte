<script lang="ts">
  // Ultracode's wave (design spec 9): seven bars that move only while a
  // turn runs with thinking on; still at 30 55 80 100 80 55 30 % otherwise.
  let { moving = false, thin = false }: { moving?: boolean; thin?: boolean } = $props();
  const bars = [
    ["var(--orange)", 0.3],
    ["var(--pink)", 0.55],
    ["var(--purple)", 0.8],
    ["var(--blue)", 1],
    ["var(--cyan)", 0.8],
    ["var(--purple)", 0.55],
    ["var(--pink)", 0.3],
  ] as const;
</script>

<span class={["wave", { thin }]} aria-hidden="true">
  {#each bars as [c, h], i (i)}
    <span class={{ "kd-bar": moving }} style="background: {c}; transform: scaleY({h}); animation-delay: {-100 * i}ms"></span>
  {/each}
</span>

<style>
  .wave {
    display: inline-flex;
    align-items: flex-end;
    gap: 1.5px;
    height: 10px;
    flex: none;
  }
  .wave span {
    width: 3px;
    height: 10px;
    border-radius: 1px;
    transform-origin: 50% 100%;
  }
  .thin {
    width: 16px;
    justify-content: center;
    gap: 1px;
  }
  .thin span {
    width: 1.5px;
    border-radius: 0;
  }
</style>
