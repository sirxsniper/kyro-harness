<script lang="ts">
  // One icon of the set (icons.ts). Decorative unless it has a label.
  import { icons, type IconName } from "./icons";

  let {
    name,
    size = 16,
    label,
    class: cls = "",
    style = "",
  }: { name: IconName; size?: number; label?: string; class?: string; style?: string } = $props();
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
  class={cls}
  {style}
  role={label ? "img" : undefined}
  aria-label={label}
  aria-hidden={label ? undefined : "true"}
  focusable="false">{@html icons[name]}</svg>
