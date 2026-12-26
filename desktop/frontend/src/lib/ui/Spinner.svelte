<script lang="ts">
  // The working spinner: the only icon that turns (design spec 9). Under
  // Motion off it rests as a still ring.
  import Icon from "./Icon.svelte";

  let { size = 14, color = "var(--cyan)", label }: { size?: number; color?: string; label?: string } = $props();
</script>

<Icon name="spinner" {size} {label} class="kd-spin" style="color: {color}; flex: none" />
