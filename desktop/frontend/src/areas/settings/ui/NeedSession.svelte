<script lang="ts">
  // Shown in place of Kyro's own settings while no session is open: they
  // are the engine's, read and changed through a session. A project opens
  // in the conversation (its trust and connect steps are asked there).
  import Icon from "./Icon.svelte";
  import { settings } from "../ctx.svelte";
  import { getApp } from "../../shell/app.svelte";

  const { engine } = settings();
  const shell = getApp();
</script>

<div class="card need">
  <div class="info-line">
    <Icon name="info" />
    <span>
      {#if engine.session && !engine.usable}
        This session has ended. Open it again, or another one, to change Kyro's settings.
      {:else}
        Kyro's settings are read from a session. Open a project to change them; the window's own settings below work now.
      {/if}
    </span>
    {#if shell && !engine.session}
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
