<script lang="ts">
  // A placeholder until this area's agent replaces it: the shell mounts the
  // components index.ts exports by name (their props are in index.ts; the app state is getApp() from
  // areas/shell/app.svelte.ts).
  let { name = "" }: { name?: string; [key: string]: unknown } = $props();
</script>

<div class="stub" data-stub={name} hidden></div>
