<script lang="ts">
  // What an import copied, line by line, and what it could not.
  import type { ImportResult } from "../../../lib/contract";
  import Icon from "../ui/Icon.svelte";

  let { result }: { result: ImportResult } = $props();
</script>

<ul class="done" aria-label="What was imported">
  {#each result.copied as line, i (i)}
    <li><Icon name="check" size={14} /><span>{line}</span></li>
  {/each}
  {#each result.problems as line, i (i)}
    <li class="warn"><Icon name="warn" size={14} /><span>{line}</span></li>
  {/each}
  {#if !result.copied.length && !result.problems.length}
    <li><Icon name="info" size={14} /><span>Nothing new to copy: Kyro Desktop has it all already.</span></li>
  {/if}
</ul>

<style>
  .done {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
    font: 400 13px/20px var(--k-font);
    color: var(--k-text);
  }
  li {
    display: flex;
    gap: 8px;
    align-items: flex-start;
  }
  li :global(svg) {
    margin-top: 3px;
    color: var(--k-ok);
    flex: none;
  }
  li.warn {
    color: var(--k-text2);
  }
  li.warn :global(svg) {
    color: var(--k-warn);
  }
</style>
