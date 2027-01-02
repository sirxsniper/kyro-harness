<script lang="ts">
  // The Work tab's CHECKLIST (docs/checklist.md): the locked checklist of a
  // big task as Kyro counts it, never the model's word. Its line (9/24 must ·
  // next AUTH.reset), the must items still to prove first (the first 8, then
  // Show all), the proven ones folded, the nice ones in one line, what was
  // left out and assumed folded, the audit. Drop list is /checklist off.
  import Icon from "../Icon.svelte";
  import Mark from "../Mark.svelte";
  import { runCommand } from "../lib/commands";
  import { auditWords, checkable, checklistChip, checklistGroups, itemMark, itemNote } from "../lib/checklist";
  import type { Toasts } from "../lib/host.svelte";
  import type { DesktopChecklist, DesktopChecklistItem } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";

  let { session, list, toasts }: { session: Session; list: DesktopChecklist; toasts: Toasts } = $props();

  const shown = 8;
  const groups = $derived(checklistGroups(list));
  const chip = $derived(checklistChip(list));
  const audit = $derived(auditWords(list.audit));
  const whole = $derived(checkable(list));
  let all = $state(false);
  let proven = $state(false);
  let more = $state(false);
  let armed = $state(false);
  const todo = $derived(all ? groups.todo : groups.todo.slice(0, shown));

  async function drop() {
    armed = false;
    await runCommand(session, "checklist", "off", toasts);
  }
</script>

{#snippet row(it: DesktopChecklistItem)}
  {const note = $derived(itemNote(it))}
  <li>
    <Mark state={itemMark(it)} moving={false} />
    <div class="it">
      <span class="ttext"><span class="id">{it.id}</span> {it.text}{#if it.asked}<span class="asked" title="You asked for this">asked</span>{/if}</span>
      {#if it.cmd && it.status !== "proven"}<code class="cmd" title={it.cmd}>{it.cmd}</code>{/if}
      <span class={["note", note.tone]}>{note.text}</span>
      {#if it.sources?.length}<span class="note src">read: {it.sources.join(", ")}</span>{/if}
    </div>
  </li>
{/snippet}

<section class="cl kdp-unfold" aria-labelledby="kdp-cl-h">
  <div class="kdp-head">
    <Icon name="checks" size={14} class="dim" />
    <h2 class="kdp-caps" id="kdp-cl-h">Checklist</h2>
    <span class={["kdp-chip", chip.tone]} style="margin-left: auto">{chip.text}</span>
  </div>
  <div class="pass">
    <span class="kdp-num"><strong>{list.counts.proven} of {whole}</strong> must proven</span>
    <span class="kdp-meta">after the last change</span>
  </div>
  <div class="kdp-bar" role="progressbar" aria-label="Must items proven" aria-valuemin="0" aria-valuemax={whole} aria-valuenow={list.counts.proven}>
    <span style:transform={`scaleX(${whole ? list.counts.proven / whole : 0})`}></span>
  </div>
  <p class="line kdp-num">{list.line + (list.by ? " · locked by " + list.by : "")}</p>

  {#if groups.todo.length}
    <ul class="items" aria-label="Still to prove">
      {#each todo as it (it.id)}{@render row(it)}{/each}
    </ul>
    {#if groups.todo.length > shown}
      <button type="button" class="kdp-btn link small fold" aria-expanded={all} onclick={() => (all = !all)}>{all ? "Show fewer" : `Show all ${groups.todo.length} still to prove`}</button>
    {/if}
  {/if}

  {#if groups.proven.length}
    <button type="button" class="kdp-btn link small fold" aria-expanded={proven} onclick={() => (proven = !proven)}>
      <Icon name={proven ? "dash" : "plus"} size={12} />{groups.proven.length} proven
    </button>
    {#if proven}
      <ul class="items" aria-label="Proven">
        {#each groups.proven as it (it.id)}{@render row(it)}{/each}
      </ul>
    {/if}
  {/if}

  {#if groups.nice.length}
    <p class="nice"><span class="cap">Nice</span> {groups.nice.map((i) => i.id + (i.status === "proven" ? " ✓" : "")).join(", ")}</p>
  {/if}

  {#if audit.text}<p class={["audit", audit.tone]}>{audit.text}</p>{/if}

  {#if list.left_out.length || list.notes?.length || list.unapplied?.length || list.reviewed}
    <button type="button" class="kdp-btn link small fold" aria-expanded={more} onclick={() => (more = !more)}>
      <Icon name={more ? "dash" : "plus"} size={12} />{list.left_out.length ? `${list.left_out.length} left out, ` : ""}notes
    </button>
    {#if more}
      <dl class="facts">
        {#if list.left_out.length}
          <dt>Left out</dt>
          <dd>{#each list.left_out as x (x.id)}<div><span class="id">{x.id}</span> {x.why}</div>{/each}</dd>
        {/if}
        {#if list.unapplied?.length}
          <dt>Proposed</dt>
          <dd>{#each list.unapplied as u, i (i)}<div>{u} <span class="dim">(not applied)</span></div>{/each}</dd>
        {/if}
        {#if list.notes?.length}
          <dt>Notes</dt>
          <dd>{#each list.notes as n, i (i)}<div>{n}</div>{/each}</dd>
        {/if}
        {#if list.reviewed}
          <dt>Checked</dt>
          <dd>for what is missing by {list.reviewed}</dd>
        {/if}
      </dl>
    {/if}
  {/if}

  <div class="acts">
    {#if armed}
      <div class="confirm kdp-pop" role="group" aria-label="Drop this checklist?">
        <span class="q">Drop this checklist?</span>
        <button type="button" class="kdp-btn danger-solid small" onclick={drop}>Drop it</button>
        <button type="button" class="kdp-btn ghost small keep" onclick={() => (armed = false)}>Keep it</button>
      </div>
    {:else}
      <button type="button" class="kdp-btn ghost small" onclick={() => (armed = true)}>Drop list</button>
    {/if}
  </div>
</section>

<style>
  .cl {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .cl :global(.dim) {
    color: var(--p-text-3);
  }
  .pass {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text);
  }
  .pass strong {
    font-weight: 600;
  }
  .line {
    margin: 0;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
    overflow-wrap: anywhere;
  }
  .items {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .items li {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 4px 0;
  }
  .items li > :global(.mark) {
    margin-top: 2px;
  }
  .it {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .ttext {
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text);
    overflow-wrap: anywhere;
  }
  .id {
    font: 500 11.5px/18px var(--p-mono);
    color: var(--p-text-3);
  }
  .asked {
    margin-left: 6px;
    padding: 0 5px;
    border-radius: 4px;
    font: 500 11px/16px var(--p-ui);
    background: var(--p-info-bg);
    color: var(--p-light);
    vertical-align: 1px;
  }
  .cmd {
    font: 400 12px/18px var(--p-mono);
    color: var(--p-cyan-text);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .note {
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-3);
    overflow-wrap: anywhere;
  }
  .note.warn {
    color: var(--p-warn);
  }
  .note.ok {
    color: var(--p-text-2);
  }
  .note.src {
    font-size: 12px;
  }
  .fold {
    align-self: flex-start;
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .nice,
  .audit {
    margin: 0;
    font: 400 12.5px/18px var(--p-ui);
    color: var(--p-text-2);
    overflow-wrap: anywhere;
  }
  .cap {
    font: 600 11px/16px var(--p-ui);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--p-text-3);
    margin-right: 4px;
  }
  .audit.ok {
    color: var(--p-ok);
  }
  .audit.warn {
    color: var(--p-warn);
  }
  .facts {
    margin: 0;
    display: grid;
    grid-template-columns: 76px minmax(0, 1fr);
    gap: 6px 12px;
    font: 400 12.5px/18px var(--p-ui);
  }
  .facts dt {
    color: var(--p-text-3);
  }
  .facts dd {
    margin: 0;
    color: var(--p-text);
    overflow-wrap: anywhere;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .facts .dim {
    color: var(--p-text-3);
  }
  .acts {
    display: flex;
    gap: 8px;
    margin-top: 2px;
  }
  .confirm {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 2px 10px;
    min-height: 32px;
    padding: 2px 2px 2px 12px;
    border-radius: 8px;
    background: var(--p-warn-bg);
    max-width: 100%;
  }
  .q {
    font: 600 13px/18px var(--p-ui);
    color: var(--p-warn);
  }
  .keep {
    color: var(--p-text);
  }
</style>
