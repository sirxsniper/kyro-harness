<script lang="ts">
  // The engine setup's question (installing a plugin, adding an MCP server,
  // a key written out): what it will add, in its own lines, then its
  // options; the last one is always "no".
  import type { SetupAsks } from "../ctx.svelte";
  import Modal from "../ui/Modal.svelte";
  import SetupLines from "../ui/SetupLines.svelte";

  let { setup }: { setup: SetupAsks } = $props();
  // a pick list is SkillPick's
  const q = $derived(setup.current?.ask.multi ? undefined : setup.current);
</script>

{#if q}
  <Modal title={q.ask.title} wide onclose={() => q.answer(-1)}>
    {#if q.note}<p class="step">{q.note}</p>{/if}
    {#if q.lines.length}<div class="box"><SetupLines lines={q.lines} /></div>{/if}
    {#if q.ask.detail && q.ask.detail.includes("\n")}
      <!-- a preview of several lines (what a skill import adds): framed, scrolled when long -->
      <div class="dlg-body detail">{q.ask.detail}</div>
    {:else if q.ask.detail}<p class="dlg-body">{q.ask.detail}</p>{/if}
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
  .step {
    margin: -8px 0 0;
    font: 500 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .detail {
    max-height: 44vh;
    overflow: auto;
    padding: 12px 14px;
    border-radius: 10px;
    border: 1px solid var(--k-line-soft);
    background: var(--k-bg);
    font-size: 13px;
    line-height: 20px;
  }
  .box {
    max-height: 40vh;
    overflow: auto;
    border-radius: 10px;
    border: 1px solid var(--k-line-soft);
    background: var(--k-bg);
    padding-top: 8px;
  }
</style>
