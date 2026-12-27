<script lang="ts">
  // One icon of the design's set (icons.ts). Decorative unless it has a label.
  import { icons, type IconName } from "../icons";

  let { name, size = 16, spin = false, label }: { name: IconName; size?: number; spin?: boolean; label?: string } = $props();
</script>

<svg
  width={size}
  height={size}
  viewBox="0 0 20 20"
  fill="none"
  stroke="currentColor"
  stroke-width="1.5"
  stroke-linecap="round"
  stroke-linejoin="round"
  class={["ic", { "kd-spin": spin }]}
  role={label ? "img" : undefined}
  aria-label={label}
  aria-hidden={label ? undefined : "true"}>{@html icons[name]}</svg>

<style>
  .ic {
    flex: none;
    display: block;
  }
</style>
