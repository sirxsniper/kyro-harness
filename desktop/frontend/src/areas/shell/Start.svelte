<script lang="ts">
  // No session open (and not the first run): the tile and the wordmark,
  // Open a folder, and the recent projects to start in.
  import { Button, Icon, Tile, Wordmark, ago } from "../../lib/ui";
  import { getApp } from "./app.svelte";

  const app = getApp();
  const recent = $derived([...app.projects].sort((a, b) => b.lastOpened - a.lastOpened).slice(0, 6));
</script>

<div class="start">
  <div class="brand"><Tile size={48} /><Wordmark height={32} wordSize={22} /></div>
  <h1>Open a project to start.</h1>
  <p>Kyro works in a folder: it reads it, runs commands there and changes files when you allow it.</p>
  <Button variant="primary" size="lg" icon="folder" kbd={app.keys("openFolder")} onclick={() => app.openFolder()}>Open a folder…</Button>
  {#if recent.length}
    <div class="recent">
      <h2 class="caption">Recent</h2>
      {#each recent as p (p.folder)}
        <button type="button" class="proj" disabled={p.missing} onclick={() => app.newSession(p.folder)}>
          <Icon name="folder" size={16} />
          <span class="n">{p.name}</span>
          <span class="f">{p.missing ? "missing" : p.folder}</span>
          <span class="w">{ago(p.lastOpened)}</span>
        </button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .start {
    margin: auto;
    width: min(560px, calc(100% - 48px));
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 14px;
    text-align: center;
    padding: 40px 0;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 16px;
    margin-bottom: 8px;
  }
  h1 {
    font: 600 22px/28px var(--display);
  }
  p {
    font: 400 14px/22px var(--font);
    color: var(--text-2);
    max-width: 440px;
  }
  .recent {
    width: 100%;
    margin-top: 18px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    text-align: left;
  }
  .recent h2 {
    padding: 0 10px 6px;
  }
  .proj {
    display: grid;
    grid-template-columns: 16px auto minmax(0, 1fr) auto;
    gap: 10px;
    align-items: center;
    height: 36px;
    padding: 0 10px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--text-2);
    font: 400 13px var(--font);
    text-align: left;
  }
  .proj:hover:not(:disabled) {
    background: var(--surface-1);
    color: var(--text);
  }
  .proj:disabled {
    opacity: 0.5;
  }
  .n {
    color: var(--text);
    font-weight: 600;
  }
  .f {
    font: 400 12px var(--mono);
    color: var(--text-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .w {
    font-size: 12px;
    color: var(--text-3);
  }
</style>
