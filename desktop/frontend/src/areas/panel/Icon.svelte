<script lang="ts">
  // One of the design's icons (lib/icons.ts), decorative unless it has a label.
  import { icons, type IconName } from "./lib/icons";

  let { name, size = 16, label, spin = false, class: cls = "" }: { name: IconName; size?: number; label?: string; spin?: boolean; class?: string } = $props();
</script>

<svg
  class={["kdp-icon", cls, spin && "kdp-spin"]}
  width={size}
  height={size}
  viewBox="0 0 20 20"
  fill="none"
  stroke="currentColor"
  stroke-width="1.5"
  stroke-linecap="round"
  stroke-linejoin="round"
  role={label ? "img" : undefined}
  aria-label={label}
  aria-hidden={label ? undefined : "true"}
>{@html icons[name]}</svg>

<style>
  .kdp-icon {
    flex: none;
    display: block;
  }
</style>
