<script lang="ts">
  // The output viewer (design spec 8f): a drawer over the right panel with
  // one tool call's whole output (read from its file when long), its diff
  // in full, previous and next output, Copy. Built when opened, gone when
  // closed. Esc closes it.
  import { Button, Chip, Icon, toolLook } from "../../lib/ui";
  import type { Item, ToolCallFields } from "../../lib/contract";
  import { getApp } from "../shell/app.svelte";
  import Diff from "./Diff.svelte";
  import { whole } from "./text";

  const app = getApp();
  const sel = $derived(app.ui.output);
  const session = $derived(sel ? app.sessions.get(sel.session) : undefined);
  const list = $derived((session?.t.items ?? []).filter((i) => i.kind === "tool_call" && ((i.fields as ToolCallFields).result || (i.fields as ToolCallFields).diff)).slice(-200));
  const at = $derived(list.findIndex((i) => i.id === sel?.item));
  const item = $derived(at >= 0 ? list[at] : (session?.t.items.find((i) => i.id === sel?.item) as Item | undefined));
  const f = $derived(item?.fields as ToolCallFields | undefined);
  const look = $derived(f ? toolLook(f.name, f.family, f.status) : undefined);
  let text = $state("");
  let box = $state<HTMLDivElement>();

  $effect(() => {
    const r = f?.result;
    text = "";
    if (!r) return;
    let live = true;
    void whole(r).then((t) => live && (text = t));
    return () => {
      live = false;
    };
  });

  const CAP = 5000;
  const lines = $derived(text ? text.split("\n") : []);
  const shownLines = $derived(lines.length > CAP ? lines.slice(-CAP) : lines);
  const first = $derived(lines.length - shownLines.length);
  const exit = $derived(f?.exit_code);
  const fail = (l: string) => /\b(FAIL|FAILED|failed|Error|ERROR|error:|panic)\b|✗|✕|×/.test(l);
  let top = $state(1);

  function go(d: number) {
    const n = list[at + d];
    if (n && sel) app.ui.output = { session: sel.session, item: n.id };
  }

  function close() {
    app.ui.output = undefined;
  }

  function scrolled() {
    if (!box) return;
    top = Math.floor(box.scrollTop / 20) + 1;
  }

  $effect(() => {
    if (!sel) return;
    const k = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !e.defaultPrevented) {
        e.preventDefault();
        close();
      }
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  });
</script>

{#if sel && f && look}
  <aside class="viewer kd-drawer" aria-label="Tool output">
    <div class="head">
      {#if f.flags?.length || f.unasked}<Icon name="flag" size={14} style="color: var(--orange)" />{/if}
      <Icon name={look.icon} size={16} style="color: {look.color}" />
      <span class="label">{f.label || f.name}</span>
      {#if f.summary}<span class="sum">{f.summary}</span>{/if}
      {#if exit !== undefined}<span class={exit === 0 ? "ok" : "bad"}>exit {exit}</span>{/if}
      {#if f.added || f.removed}<span class="ok">+{f.added ?? 0}</span><span class="bad">−{f.removed ?? 0}</span>{/if}
      {#each f.flags ?? [] as fl (fl)}<Chip kind="danger">{fl.toUpperCase()}</Chip>{/each}
      <span class="grow"></span>
      {#if at >= 0}<span class="pos tnum">{at + 1} of {list.length}</span>{/if}
      <Button variant="icon" size="sm" icon="chevron-left" label="Previous output" disabled={at <= 0} onclick={() => go(-1)} />
      <Button variant="icon" size="sm" icon="chevron-right" label="Next output" disabled={at < 0 || at >= list.length - 1} onclick={() => go(1)} />
      <Button variant="icon" size="sm" icon="copy" label="Copy the output" onclick={() => app.copy(text || "")} />
      <Button variant="icon" size="sm" icon="close" label="Close" onclick={close} />
    </div>
    <div class="body" bind:this={box} onscroll={scrolled}>
      {#if f.diff}
        <div class="diffbox"><Diff diff={f.diff} path={f.path || f.summary} fold={0} more={f.diff_more} /></div>
      {/if}
      {#if shownLines.length}
        {#if first}<div class="cut">… the first {first.toLocaleString()} lines are in the file</div>{/if}
        <div class="out" role="log">
          {#each shownLines as l, i (i)}<div class={["ln", { fail: fail(l) }]}><span class="n tnum">{first + i + 1}</span><span class="t">{l}</span></div>{/each}
        </div>
      {:else if !f.diff}
        <p class="empty">{f.result ? "Reading the output…" : "No tool output to show yet."}</p>
      {/if}
    </div>
    {#if lines.length}
      <div class="foot tnum">
        <span>lines {top} to {Math.min(lines.length, top + 39)} of {lines.length.toLocaleString()}</span>
        {#if lines.length > top + 39}<span>{(lines.length - top - 39).toLocaleString()} more lines · PgDn</span>{/if}
      </div>
    {/if}
  </aside>
{/if}

<style>
  .viewer {
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    width: min(560px, 100%);
    background: var(--surface-2);
    border-left: 1px solid var(--line);
    box-shadow: var(--shadow-pop);
    display: flex;
    flex-direction: column;
    z-index: 20;
  }
  .head {
    height: 52px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 8px 0 16px;
    border-bottom: 1px solid var(--line-soft);
    min-width: 0;
    font: 400 13px var(--font);
  }
  .label {
    font-weight: 600;
    color: var(--accent-text);
    flex: none;
  }
  .sum {
    font: 400 12.5px var(--mono);
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .ok {
    color: var(--ok-text);
    flex: none;
  }
  .bad {
    color: var(--bad);
    flex: none;
  }
  .grow {
    flex: 1;
  }
  .pos {
    color: var(--text-3);
    font-size: 12px;
    flex: none;
    margin-right: 4px;
  }
  .body {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: 12px 0;
  }
  .diffbox {
    padding: 0 16px 12px;
  }
  .out {
    font: 400 12.5px/20px var(--mono);
    color: var(--text-2);
  }
  .ln {
    display: grid;
    grid-template-columns: 48px minmax(0, 1fr);
    gap: 12px;
    padding-right: 16px;
  }
  .ln .n {
    text-align: right;
    color: var(--text-3);
  }
  .ln .t {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .ln.fail .t {
    color: var(--bad);
  }
  .cut,
  .empty {
    padding: 0 16px 8px;
    color: var(--text-3);
    font: 400 12.5px var(--font);
  }
  .foot {
    height: 32px;
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 16px;
    border-top: 1px solid var(--line-soft);
    font: 400 12px var(--font);
    color: var(--text-3);
  }
</style>
