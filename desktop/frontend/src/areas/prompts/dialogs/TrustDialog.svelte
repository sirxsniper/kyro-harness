<script lang="ts">
  // "Do you trust the files in this folder?" (design spec 8k; the engine's
  // trust picker, onboard.go): asked before a folder's files can change what
  // Kyro does, with a warning for a home folder or the top of a disk. It must
  // be answered: no answers it closes the session.
  import type { Item } from "../../../lib/contract";
  import Icon from "../Icon.svelte";
  import Modal from "./Modal.svelte";
  import type { Answer, Gate } from "../held.svelte";
  import { pathBreaks, trustOptions, trustParts } from "../logic";

  let {
    item,
    folder,
    pending = false,
    error = "",
    gate,
    answer,
  }: { item: Item<"picker">; folder: string; pending?: boolean; error?: string; gate: Gate; answer: (a: Answer) => void } = $props();

  const parts = $derived(trustParts(item.fields.title));
  const opts = $derived(trustOptions(item.fields));
  const where = $derived(parts.folder || folder);
  // The warning's first sentence in bold, as the design draws it.
  const warnHead = $derived(parts.warning.split(/(?<=\.)\s/)[0] ?? "");
  const warnRest = $derived(parts.warning.slice(warnHead.length).trim());

  const fileRE = /(\.kyro\/[\w-]+(?:\.json)?|[A-Z][A-Z_]*\.md)/;

  function pick(id: string | undefined) {
    if (!id || pending || gate.settling()) return;
    answer({ option_id: id });
  }

  // Yes has the focus first, as the terminal's list starts on it (the
  // dialog's own first focus would be No, which closes the session)
  const first = (el: HTMLButtonElement) => queueMicrotask(() => el.focus());
</script>

<Modal labelledby={item.id + "-t"} describedby={item.id + "-d"} cancelable={false}>
  <div class="head">
    <span class="tile" aria-hidden="true"><Icon name="folder" size={20} /></span>
    <div class="head-text">
      <h2 id={item.id + "-t"}>{parts.question || "Do you trust the files in this folder?"}</h2>
      <code class="where kdp-path">{#each pathBreaks(where) as part, i (i)}{#if i}<wbr />{/if}{part}{/each}</code>
    </div>
  </div>
  <div class="body" id={item.id + "-d"}>
    {#each parts.paragraphs as p, i (i)}
      <p>{#each p.split(fileRE) as bit, j (j)}{#if j % 2 === 1}<code class="file">{bit}</code>{:else}{bit}{/if}{/each}</p>
    {/each}
    {#if parts.warning}
      <div class="warning" role="note">
        <Icon name="warn" size={16} />
        <span><strong>{warnHead}</strong>{warnRest ? " " + warnRest : ""}</span>
      </div>
    {/if}
    <p class="small">Until you trust it: no instructions, commands, MCP servers, hooks, status line or code intelligence from this folder.</p>
  </div>
  {#if error}<div class="kdp-error" role="alert">{error}</div>{/if}
  <div class="kdp-buttons">
    <button type="button" class="kdp-btn" disabled={pending || !opts.no} onclick={() => pick(opts.no)}>No, close it</button>
    <button type="button" class="kdp-btn primary" disabled={pending || !opts.yes} onclick={() => pick(opts.yes)} {@attach first}>Yes, trust this folder</button>
  </div>
</Modal>

<style>
  .head {
    display: flex;
    gap: 12px;
    align-items: center;
  }
  .tile {
    width: 40px;
    height: 40px;
    flex: none;
    border-radius: var(--r-card);
    background: var(--info-bg);
    color: var(--accent);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .head-text {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .where {
    font: 400 13px/18px var(--mono);
    color: var(--text-2);
  }
  .body {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .body p {
    color: var(--text-2);
  }
  /* The files named in a paragraph: plain code in the cyan text colour,
     no chip (FirstRun board). */
  .file {
    font: 400 12.5px var(--mono);
    color: var(--cyan-text);
  }
  .body p.small {
    font-size: 12.5px;
    line-height: 18px;
    color: var(--text-3);
  }
  .warning {
    display: flex;
    gap: 10px;
    align-items: flex-start;
    padding: 10px 12px;
    border-radius: var(--r-card);
    background: var(--warn-bg);
    color: var(--text);
    font: 400 13px/20px var(--font);
  }
  .warning :global(svg) {
    color: var(--warn);
    margin-top: 2px;
  }
  .warning strong {
    color: var(--warn-text);
    font-weight: 600;
  }
</style>
