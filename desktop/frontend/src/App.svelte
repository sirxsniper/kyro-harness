<script lang="ts">
  // The app: makes the window's state (areas/shell/app.svelte.ts) once,
  // hands it to every area through the context, installs the shell's keys
  // and draws the shell.
  import { onMount } from "svelte";
  import type { Backend } from "./lib/contract";
  import { App, setApp } from "./areas/shell/app.svelte";
  import { installKeys } from "./areas/shell/keys";
  import Shell from "./areas/shell/Shell.svelte";

  let { backend }: { backend: Backend } = $props();
  // svelte-ignore state_referenced_locally
  const app = new App(backend);
  setApp(app);
  // Development builds and the mock show the state to the console and tests.
  if (import.meta.env.DEV) (window as unknown as { kdApp?: App }).kdApp = app;

  onMount(() => {
    const keys = installKeys();
    void app.start();
    return () => {
      keys();
      app.close();
    };
  });
</script>

<Shell />
