<script lang="ts">
  // Shown in place of Kyro's own settings while no session is open: they
  // are the engine's, read and changed through a session.
  import Icon from "./Icon.svelte";
  import { settings } from "../ctx.svelte";

  const { engine } = settings();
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
  </div>
</div>
