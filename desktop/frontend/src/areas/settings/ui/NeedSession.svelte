<script lang="ts">
  // Shown in place of Kyro's own settings while no session runs: they are
  // the engine's, read and changed through a session (another one of the
  // same project that runs is used when the one on screen has ended). With a project open it
  // starts a session there, Settings staying open; with none it opens one
  // (its trust and connect steps are asked in the conversation).
  import Icon from "./Icon.svelte";
  import { settings } from "../ctx.svelte";
  import { getApp } from "../../shell/app.svelte";
  import { folderName } from "../../../lib/ui/format";

  const { engine } = settings();
  const shell = getApp();
  const folder = $derived(shell?.folder ?? "");
  let starting = $state(false);

  async function start() {
    starting = true;
    try {
      await shell?.openFolder(folder, { stay: true });
    } finally {
      starting = false;
    }
  }
</script>

<div class="card need">
  <div class="info-line">
    <Icon name="info" />
    <span>
      {#if engine.session && !engine.usable}
        This session has ended, and no other session {folder ? `of ${folderName(folder)} ` : ""}runs. Start one to change Kyro's settings.
      {:else}
        Kyro's settings are read from a session. {folder ? "Start one" : "Open a project"} to change them; the window's own settings below work now.
      {/if}
    </span>
    {#if shell && folder}
      <button type="button" class="btn small open" disabled={starting} onclick={start}><Icon name="plus" size={14} />Start a session in {folderName(folder)}</button>
    {:else if shell}
      <button type="button" class="btn small open" onclick={() => shell.openFolder()}><Icon name="folder" size={14} />Open a project…</button>
    {/if}
  </div>
</div>

<style>
  .open {
    margin-left: auto;
    align-self: center;
  }
</style>
