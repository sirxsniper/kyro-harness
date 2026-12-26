<script lang="ts">
  // The engine setup's question (installing a plugin, adding an MCP server,
  // a key written out): what it will add, in its own lines, then its
  // options; the last one is always "no".
  import type { SetupAsks } from "../ctx.svelte";
  import Modal from "../ui/Modal.svelte";
  import SetupLines from "../ui/SetupLines.svelte";

  let { setup }: { setup: SetupAsks } = $props();
  const q = $derived(setup.current);
</script>

{#if q}
  <Modal title={q.ask.title} wide onclose={() => q.answer(-1)}>
    {#if q.lines.length}<div class="box"><SetupLines lines={q.lines} /></div>{/if}
    {#if q.ask.detail}<p class="dlg-body">{q.ask.detail}</p>{/if}
    {#snippet buttons()}
      <!-- Windows puts the main answer last: "No" first, then the others, the first option rightmost. -->
      {#each [...q.ask.options.keys()].reverse() as i (i)}
        {const last = $derived(i === q.ask.options.length - 1)}
        <button type="button" class={["btn", { primary: i === 0 }]} onclick={() => q.answer(last ? -1 : i)}>{q.ask.options[i]}</button>
      {/each}
    {/snippet}
  </Modal>
{/if}

<style>
  .box {
    max-height: 40vh;
    overflow: auto;
    border-radius: 10px;
    border: 1px solid var(--k-line-soft);
    background: var(--k-bg);
    padding-top: 8px;
  }
</style>
