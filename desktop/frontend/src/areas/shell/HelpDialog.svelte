<script lang="ts">
  // Keys and commands (design spec 8h, Ctrl /): the window's keys as you
  // set them, and the session's commands by group. Esc or Close closes it.
  import { Button, Kbd } from "../../lib/ui";
  import { getApp } from "./app.svelte";

  const app = getApp();
  let box = $state<HTMLDivElement>();

  const keys: [string, string][] = [
    ["send", "Send"],
    ["newline", "New line"],
    ["afterTurn", "Send after this turn"],
    ["takeBack", "Take back a message"],
    ["stop", "Stop"],
    ["rewind", "Rewind"],
    ["answerNow", "Answer now"],
    ["mode", "Next mode (Ask, Auto, Bypass)"],
    ["palette", "Search or run a command"],
    ["commands", "Commands"],
    ["newSession", "New session"],
    ["newWindow", "New window"],
    ["openFolder", "Open a folder"],
    ["toolOutput", "Tool output (on a tool row)"],
    ["settings", "Settings"],
    ["options", "Options"],
    ["attach", "Attach"],
    ["context", "Context"],
    ["workView", "The work view"],
    ["changes", "Changes"],
    ["sessions", "Sessions"],
    ["search", "Search in this conversation"],
    ["history", "Messages you sent here"],
    ["sidebar", "Show or hide the sessions"],
    ["rightPanel", "Show or hide the right panel"],
    ["rename", "Rename the session"],
    ["editor", "Write in your editor"],
    ["thinking", "Show thinking"],
    ["copyLastReply", "Copy the last reply"],
    ["undo", "Undo last turn"],
    ["redo", "Redo"],
    ["quit", "Quit"],
  ];

  const groups = $derived.by(() => {
    const out = new Map<string, { name: string; description: string }[]>();
    for (const c of app.active?.t.state.commands ?? []) {
      const g = c.group || "Commands";
      if (!out.has(g)) out.set(g, []);
      out.get(g)!.push(c);
    }
    return [...out.entries()];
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
        {#each keys as [action, label] (action)}
          {#if app.keys(action)}
            <div class="row"><span>{label}</span><Kbd keys={app.keys(action)} /></div>
          {/if}
        {/each}
      </section>
      <section>
        {#each groups as [g, list] (g)}
          <h3 class="caption">{g}</h3>
          {#each list as c (c.name)}
            <div class="row"><span class="mono">/{c.name}</span><span class="d">{c.description}</span></div>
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
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(320px, 100%), 1fr));
    gap: 24px;
    overflow: auto;
    min-height: 0;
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
  .mono {
    font: 400 12.5px var(--mono);
    color: var(--cyan-text);
    flex: none;
  }
  .d {
    color: var(--text-2);
    font-size: 12.5px;
    text-align: right;
  }
</style>
