<script lang="ts">
  // The settings area's dev page: the shell's app state on the mock
  // backend, each new session's core taught the engine's settings and its
  // first steps (mockEngine), then the Settings window or the first run.
  import type { OpenSessionRequest } from "../../../lib/contract";
  import { mockBackend } from "../../../lib/backend/mock";
  import { App, setApp } from "../../shell/app.svelte";
  import SettingsWindow from "../SettingsWindow.svelte";
  import FirstRun from "../firstrun/FirstRun.svelte";
  import { mockEngine } from "./mockEngine";

  const params = new URLSearchParams(location.search);
  const first = params.has("firstrun");
  const backend = mockBackend({ firstRun: first, speed: 1 });
  const open = backend.openSession.bind(backend);
  backend.openSession = async (req: OpenSessionRequest) => {
    const info = await open(req);
    const core = backend.cores.get(info.id)!;
    core.scenarios.unshift(mockEngine(core, { firstRun: first }));
    return info;
  };
  const app = new App(backend);
  setApp(app);
  let ready = $state(false);
  let closed = $state(false);

  app.start().then(async () => {
    if (!first && !params.has("nosession")) await app.openFolder("D:\\Projects\\kyro-console");
    app.ui.view = "settings";
    app.ui.nav = { arg: params.get("section") ?? undefined };
    ready = true;
  });
</script>

<div class="dev">
  {#if ready}
    {#if first && app.firstRun}
      <FirstRun />
    {:else if closed}
      <button type="button" onclick={() => (closed = false)}>Open Settings again</button>
    {:else}
      <SettingsWindow onclose={() => (closed = true)} />
    {/if}
  {/if}
</div>

<style>
  .dev {
    height: 100vh;
  }
</style>
