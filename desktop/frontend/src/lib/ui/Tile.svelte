<script lang="ts">
  // The app's mark (design spec 1a): a dark tile with a window rule and the
  // pixel K in the brand gradient, the same in both themes. edge "open"
  // runs a light once round it (the opening), "work" while Kyro works.
  let { size = 16, label, edge = "", grow = false }: { size?: number; label?: string; edge?: "" | "open" | "work"; grow?: boolean } = $props();
  const id = "kd-tile-" + Math.random().toString(36).slice(2, 8);
</script>

{#snippet tile()}
  <svg width={size} height={size} viewBox="0 0 32 32" role={label ? "img" : undefined} aria-label={label} aria-hidden={label ? undefined : "true"} style="flex: none; display: block">
    <defs>
      <linearGradient id={id} x1="0" y1="0" x2="32" y2="20" gradientUnits="userSpaceOnUse">
        <stop offset="0" stop-color="#7FA5FF" />
        <stop offset="1" stop-color="#5ED3E0" />
      </linearGradient>
    </defs>
    <rect width="32" height="32" rx="8" fill="#0E1A36" />
    <rect x="0.5" y="0.5" width="31" height="31" rx="7.5" fill="none" stroke="#5ED3E0" stroke-opacity="0.35" />
    <path d="M5 8.5h22" stroke="#5ED3E0" stroke-opacity="0.35" />
    <path transform="translate(10 13)" fill="url(#{id})" d="M0 0h4v2h-4zM8 0h4v2h-4zM0 2h4v2h-4zM7 2h4v2h-4zM0 4h9v2h-9zM0 6h9v2h-9zM0 8h4v2h-4zM7 8h4v2h-4zM0 10h4v2h-4zM8 10h4v2h-4z" />
  </svg>
{/snippet}

{#if edge || grow}
  <span class={["edge-wrap", { "kd-tile-in": grow }]} style="border-radius: {Math.round(size / 4) + 1}px">
    {#if edge}<span class={["light", edge === "open" ? "kd-edge" : "kd-edge-work"]} aria-hidden="true"></span>{/if}
    <span class="inner">{@render tile()}</span>
  </span>
{:else}
  {@render tile()}
{/if}

<style>
  .edge-wrap {
    position: relative;
    display: inline-flex;
    padding: 1px;
    overflow: hidden;
    flex: none;
  }
  .light {
    position: absolute;
    inset: -50%;
    opacity: 0;
    background: conic-gradient(from 0deg, transparent 0deg, transparent 290deg, #bfd2ff 340deg, #ffffff 356deg, transparent 360deg);
  }
  .inner {
    position: relative;
    display: flex;
  }
</style>
