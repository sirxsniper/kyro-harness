<script lang="ts">
  // The Ultracode wave (design spec 9): 7 bars, moving only while Ultracode
  // is on, thinking is on and a turn runs; otherwise still at fixed heights.
  let { moving = false, dim = false }: { moving?: boolean; dim?: boolean } = $props();
  const colors = ["#F08A5D", "#E07BB0", "#B48CFF", "#8FA8FF", "#5ED3E0", "#B48CFF", "#E07BB0"];
  const still = [0.3, 0.55, 0.8, 1, 0.8, 0.55, 0.3];
</script>

<span class="wave" aria-hidden="true" style:opacity={dim ? 0.6 : 1}>
  {#each colors as c, i (i)}
    <span
      class={{ "kd-bar": moving }}
      style="background: {c}; {moving ? `animation-delay: ${-100 * i}ms` : `transform: scaleY(${still[i]})`}"></span>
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
</style>
