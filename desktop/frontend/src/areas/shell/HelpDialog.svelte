<script lang="ts">
  // Keys and commands (design spec 8h, Ctrl /): the window's keys as you
  // set them, and the session's commands by group. Esc or Close closes it.
  import { Button, Kbd } from "../../lib/ui";
  import { getApp } from "./app.svelte";
  // the same words as the palette and Settings › Keyboard
  import { groupOrder, mergeCommands } from "../composer/commands";
  import { keyGroups } from "../settings/sections/keys";

  const app = getApp();
  let box = $state<HTMLDivElement>();

  const keys = keyGroups.flatMap((g) => g.actions);

  // the session's commands as the palette lists them: its groups, its order, its words
  const groups = $derived.by(() => {
    const part = app.active?.t.state.commands;
    if (!part?.length) return [];
    const list = mergeCommands(part);
    return groupOrder.map((g) => [g, list.filter((c) => c.group === g)] as const).filter(([, l]) => l.length);
  });

  $effect(() => {
    box?.querySelector<HTMLElement>("button")?.focus();
  });

  function key(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      app.ui.help = false;
    }
  }
</script>

<div class="scrim kd-fade" role="presentation" onclick={(e) => e.target === e.currentTarget && (app.ui.help = false)} onkeydown={key}>
  <div class="dialog kd-dialog" role="dialog" aria-modal="true" aria-labelledby="kd-help-t" bind:this={box}>
    <div class="head">
      <h2 id="kd-help-t">Keys and commands</h2>
      <Button variant="secondary" size="sm" onclick={() => (app.ui.help = false)}>Close</Button>
    </div>
    <div class="cols">
      <section>
        <h3 class="caption">Keys</h3>
        {#each keys as a (a.id)}
          {#if app.keys(a.id)}
            <div class="row"><span class="d">{a.label}</span><Kbd keys={app.keys(a.id)} /></div>
          {/if}
        {/each}
      </section>
      <section>
        {#each groups as [g, list] (g)}
          <h3 class="caption">{g}</h3>
          {#each list as c (c.name)}
            <div class="row cmd"><span class="mono" title={"/" + c.name}>/{c.name}</span><span class="d">{c.description}</span></div>
          {/each}
        {:else}
          <h3 class="caption">Commands</h3>
          <p class="d">Open a session to see its commands.</p>
        {/each}
      </section>
    </div>
  </div>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    background: var(--scrim);
    display: flex;
    align-items: flex-start;
    justify-content: center;
    padding: 64px 16px 16px;
    z-index: 100;
  }
  .dialog {
    width: 100%;
    max-width: 880px;
    max-height: calc(100vh - 96px);
    background: var(--surface-2);
    border: 1px solid var(--line);
    border-radius: var(--r-dialog);
    box-shadow: var(--shadow-dialog);
    padding: 20px 24px 24px;
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  h2 {
    font: 600 17px/22px var(--font);
  }
  /* the list scrolls under a fade at its foot, so a row cut off says there is more */
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(320px, 100%), 1fr));
    gap: 24px;
    overflow: auto;
    min-height: 0;
    padding-bottom: 24px;
    mask-image: linear-gradient(to bottom, #000 calc(100% - 32px), transparent);
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  h3 {
    padding: 10px 0 4px;
  }
  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    min-height: 28px;
    font: 400 13px/18px var(--font);
    color: var(--text);
    border-bottom: 1px solid var(--line-soft);
  }
  /* a command: its name in a column of its own, its words after it, left-aligned */
  .row.cmd {
    justify-content: flex-start;
    align-items: baseline;
    padding: 5px 0;
  }
  .mono {
    font: 400 12.5px var(--mono);
    color: var(--cyan-text);
    flex: 0 0 172px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .d {
    flex: 1;
    min-width: 0;
    color: var(--text-2);
    font-size: 12.5px;
    text-align: left;
  }
</style>
