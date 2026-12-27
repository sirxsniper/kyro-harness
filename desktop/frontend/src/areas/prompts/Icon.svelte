<script lang="ts">
  // One icon of the spec's set: 16 px by default, the colour of its text.
  import { icons, type IconName } from "./icons";

  let { name, size = 16, spin = false, class: cls = "" }: { name: IconName; size?: number; spin?: boolean; class?: string } = $props();
</script>

<svg
  class={["kdp-icon", cls, { "kd-spin": spin }]}
  width={size}
  height={size}
  viewBox="0 0 20 20"
  fill="none"
  stroke="currentColor"
  stroke-width="1.5"
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true">{@html icons[name]}</svg>

<style>
  .kdp-icon {
    flex: none;
  }
</style>
