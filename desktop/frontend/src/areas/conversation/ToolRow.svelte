<script lang="ts">
  // A tool call row (design spec 4, 7): ⚑ when flagged, the tool's icon in
  // its colour, its label and what it worked on, its result (exit code,
  // +N −N, a count), danger chips, its time or a spinner; it folds open to
  // its diff, its output, its pictures. A running command shows its time
  // ticking and its last two lines; a failure its reason. Ctrl O on the row
  // opens the output viewer.
  import { Button, Chip, Icon, Spinner, duration, toolLook } from "../../lib/ui";
  import type { BlobRef, Item, ToolCallFields } from "../../lib/contract";
  import { getApp } from "../shell/app.svelte";
  import { clock } from "../shell/clock.svelte";
  import Diff from "./Diff.svelte";
  import Markdown from "./Markdown.svelte";
  import { blobUrl, failLine, shown } from "./text";

  let { item, session, recent = false }: { item: Item; session: string; recent?: boolean } = $props();
  const app = getApp();

  const f = $derived(item.fields as ToolCallFields & { turn?: number });
  const look = $derived(toolLook(f.name ?? "", f.family, f.status));
  const live = $derived(f.status === "writing" || f.status === "running");
  const label = $derived.by(() => {
    const n = f.label || f.name || "Tool";
    const mcp = /^([^_]+)__(.+)$/.exec(f.name ?? "");
    return mcp && (!f.label || f.label === f.name) ? `${mcp[1]} · ${mcp[2]}` : n;
  });
  const exit = $derived(f.exit_code ?? (/\bexit (-?\d+)\b/.exec(f.display ?? "")?.[1] !== undefined ? Number(/\bexit (-?\d+)\b/.exec(f.display ?? "")![1]) : undefined));
  const counts = $derived(f.added !== undefined || f.removed !== undefined);
  const resultText = $derived(shown(f.result));
  const reason = $derived((f.reason ?? "").split("\n").filter(Boolean).slice(0, 2));
  const hasBody = $derived(!!f.diff || !!resultText || (!!f.input && f.family === "command"));
  const flagged = $derived(!!f.flags?.length || !!f.unasked);
  const words: Record<string, string> = {
    delete: "DELETES",
    leave: "SENDS OUT",
    stop: "STOPS",
    system: "SYSTEM",
    discard: "DISCARDS",
    secrets: "SECRETS",
    disaster: "DISASTER",
  };

  let userOpen = $state<boolean | undefined>(undefined);
  // Checks show their results as lines (✓ passed, ✗ failed with why) under the row.
  const checks = $derived(toolLook(f.name ?? "", f.family).icon === "checks" && !f.diff && f.result_format !== "markdown");
  const open = $derived(userOpen ?? (((f.status === "error" || f.status === "attention") && !!resultText) || (recent && !!f.diff && f.status === "done")));

  $effect(() => (f.status === "running" ? clock.use() : undefined));
  const ticking = $derived(f.status === "running" && f.started_at ? duration(Math.max(0, clock.now - f.started_at)) : "");

  // the display without what the row already says (+N −N, exit N)
  const display = $derived.by(() => {
    let d = f.display ?? "";
    // "new, +1 line", "+3 −1", "+27 lines": the row shows the counts itself
    if (counts) d = d.replace(/(?:\bnew,\s*)?[+]\d+(?:\s+lines?\b)?(?:\s*[−-]\d+(?:\s+lines?\b)?)?/g, "").replace(/(?:\s*·\s*)+$/, "");
    if (exit !== undefined) d = d.replace(/\bexit -?\d+\b/, "").trim();
    // "not allowed" says it for a declined call
    if (f.status === "denied" && /^(declined|denied|not allowed)$/i.test(d.trim())) d = "";
    // the time sits in its own column
    if (f.duration_ms !== undefined) d = d.replace(/(?:^|·)\s*\d+(?:\.\d+)?(?:ms|s)\s*$/, "").trim();
    if (f.summary && d.startsWith(f.summary)) d = d.slice(f.summary.length);
    return d.replace(/^[\s·]+|[\s·]+$/g, "");
  });

  function openOutput() {
    app.ui.output = { session, item: item.id };
  }

  function key(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "o") {
      e.preventDefault();
      e.stopPropagation();
      openOutput();
    }
  }

  function failing(line: string): boolean {
    return failLine(line);
  }

  const outLines = $derived(resultText.split("\n").slice(0, 12));
  const moreOut = $derived(Math.max(0, resultText.split("\n").length - 12));
  const images = $derived((f.images ?? []) as BlobRef[]);
</script>

<div class={["tool", { live }]} data-kind="tool_call" data-status={f.status}>
  <button type="button" class="head" aria-expanded={hasBody ? open : undefined} onclick={() => hasBody && (userOpen = !open)} onkeydown={key}>
    <span class="flag">{#if flagged}<Icon name="flag" size={14} style="color: {f.unasked ? 'var(--unasked-flag)' : 'var(--orange)'}" />{/if}</span>
    <Icon name={look.icon} size={16} style="color: {look.color}; flex: none" />
    {#if f.sub}<Chip kind="role">{f.sub}</Chip>{/if}
    <span class="label">{label}</span>
    {#if f.summary}<span class="sum">{f.summary}</span>{/if}
    {#if f.status === "writing"}
      <span class="res">· {(f.size ?? 0) >= 1000 ? ((f.size ?? 0) / 1000).toFixed(1) + "k" : (f.size ?? 0)} characters so far</span>
    {:else}
      {#if counts}
        <span class="res">·</span>
        {#if f.removed === 0 && f.added && f.family === "write"}<span class="res">new,</span>{/if}
        {#if f.added}<span class="add tnum">+{f.added}</span>{/if}
        {#if f.removed}<span class="del tnum">−{f.removed}</span>{/if}
      {/if}
      {#if exit !== undefined}<span class="res">·</span><span class={exit === 0 ? "add" : "del"}>exit {exit}</span>{/if}
      {#if display}<span class="res">· {display}</span>{/if}
      {#if f.status === "denied"}<span class="res">· not allowed</span>{/if}
      {#if f.status === "stopped"}<span class="warnw">· stopped</span>{/if}
      {#if f.auto}<span class="by">by Kyro</span>{/if}
    {/if}
    {#if f.flags?.length || f.unasked}
      <span class="chips">
        {#each f.flags ?? [] as fl (fl)}<Chip kind="danger">{words[fl] ?? fl.toUpperCase()}</Chip>{/each}
        {#if f.unasked}<Chip kind="unasked">UNASKED</Chip>{/if}
      </span>
    {/if}
    <span class="time tnum">{live ? ticking : duration(f.duration_ms)}</span>
    {#if live}<Spinner size={14} />{:else if hasBody}<Icon name={open ? "chevron-down" : "chevron-right"} size={14} style="color: var(--text-3); flex: none" />{:else}<span class="cw"></span>{/if}
  </button>
  {#if f.status === "error" && reason.length && !open}
    <div class="reason">{#each reason as r, i (i)}<div>{r}</div>{/each}</div>
  {/if}
  {#if live && f.progress?.length}
    <div class="progress">{#each f.progress.slice(-2) as p, i (i)}<div>{p}</div>{/each}</div>
  {/if}
  {#if images.length && app.prefs.pictures === false}
    <!-- Settings › Appearance › Pictures in the conversation off: a line of text each -->
    <div class="pic-lines">
      {#each images as im, i (im.blob)}
        <button type="button" class="pic-line" onclick={() => (f.link ? app.openPath(f.link, "default") : app.openView("pictures", { item: im.blob }))}>
          <Icon name="image" size={12} />{im.name ?? im.alt ?? `Picture ${i + 1}`}
        </button>
      {/each}
    </div>
  {:else if images.length}
    <div class={["pics", app.prefs.pictureSize ?? "medium"]}>
      {#each images as im (im.blob)}
        <button type="button" class="pic" aria-label="Open the picture{im.name ? ' ' + im.name : ''}" onclick={() => (f.link ? app.openPath(f.link, "default") : app.openView("pictures", { item: im.blob }))}>
          <img src={blobUrl(im.blob)} alt={im.alt ?? im.name ?? "A picture the tool took"} loading="lazy" decoding="async" />
        </button>
      {/each}
    </div>
  {/if}
  {#if open && hasBody}
    <div class="body kd-unfold">
      {#if f.diff}
        <Diff diff={f.diff} path={f.path || f.summary} newFile={f.family === "write" && !f.removed} more={f.diff_more} onshowall={openOutput} />
      {:else if resultText && f.result_format === "markdown"}
        <Markdown text={resultText} />
      {:else if checks}
        <div class="checks">
          {#each outLines as l, i (i)}
            {@render checkLine(l, i)}
          {/each}
        </div>
        <div class="outfoot">
          {#if moreOut}<span>… {moreOut} more lines</span>{/if}
          <Button variant="ghost" size="sm" kbd="Ctrl+O" onclick={openOutput}>Open output</Button>
        </div>
      {:else if resultText}
        <div class="out" role="log">
          {#each outLines as l, i (i)}<div class={{ fail: failing(l) }}>{l || " "}</div>{/each}
        </div>
        <div class="outfoot">
          {#if moreOut}<span>… {moreOut} more lines</span>{/if}
          <Button variant="ghost" size="sm" kbd="Ctrl+O" onclick={openOutput}>Open output</Button>
        </div>
      {/if}
    </div>
  {/if}
</div>

{#snippet checkLine(l: string, i: number)}
  {const t = $derived(l.trimStart())}
  {#if /^(✓|ok\b|PASS)/.test(t)}<div class="ck"><span class="okm">✓</span>{t.replace(/^✓\s*/, "")}</div>
  {:else if /^(✗|✕|×|FAIL|not ok)/.test(t)}<div class="ck"><span class="badm">✗</span>{t.replace(/^[✗✕×]\s*/, "")}</div>
  {:else if /^(■|stopped)/.test(t)}<div class="ck warnl">{t}</div>
  {:else if l.startsWith("  ") || l.startsWith("\t")}<div class="ck why">{t}</div>
  {:else}<div class="ck" data-line={i}>{l || " "}</div>{/if}
{/snippet}

<style>
  .tool {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 28px;
    padding: 0 8px;
    margin: 0 -8px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    text-align: left;
    width: calc(100% + 16px);
    font: 400 13px/18px var(--font);
    color: var(--text-2);
    min-width: 0;
  }
  .head:hover {
    background: var(--surface-1);
  }
  .flag {
    width: 14px;
    flex: none;
    display: inline-flex;
  }
  .label {
    font-weight: 600;
    color: var(--text);
    min-width: 56px;
    flex: none;
  }
  .sum {
    font: 400 12.5px var(--mono);
    color: var(--text);
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .res {
    white-space: nowrap;
    flex: none;
  }
  .head > .res:last-of-type {
    flex: 0 1 auto;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .add {
    color: var(--ok-text);
    flex: none;
  }
  .del {
    color: var(--bad);
    flex: none;
  }
  .warnw {
    color: var(--warn-text);
    flex: none;
  }
  .by {
    font-size: 12px;
    color: var(--text-3);
    flex: none;
  }
  .chips {
    display: inline-flex;
    flex-wrap: wrap;
    gap: 4px;
    flex: none;
  }
  .time {
    margin-left: auto;
    color: var(--text-3);
    font-size: 12px;
    flex: none;
    padding-left: 8px;
  }
  .cw {
    width: 14px;
    flex: none;
  }
  .reason {
    padding-left: 22px;
    font: 400 12.5px/18px var(--font);
    color: var(--bad);
  }
  .progress {
    margin-left: 22px;
    padding-left: 10px;
    border-left: 1px solid var(--line);
    font: 400 12px/16px var(--mono);
    color: var(--text-3);
    white-space: pre;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .pics {
    padding-left: 22px;
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .pic {
    padding: 0;
    border: 1px solid var(--line);
    border-radius: 8px;
    overflow: hidden;
    background: var(--surface-1);
    max-height: 220px;
  }
  .pic img {
    display: block;
    max-height: 220px;
    max-width: min(100%, 480px);
    object-fit: contain;
  }
  /* Settings › Appearance › Picture size (medium: the sizes above) */
  .pics.small .pic,
  .pics.small .pic img {
    max-height: 120px;
  }
  .pics.small .pic img {
    max-width: min(100%, 260px);
  }
  .pics.large .pic,
  .pics.large .pic img {
    max-height: 380px;
  }
  .pics.large .pic img {
    max-width: min(100%, 760px);
  }
  .pic-lines {
    padding-left: 22px;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
  }
  .pic-line {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    border: 0;
    padding: 0;
    background: none;
    font: 400 12.5px/20px var(--font);
    color: var(--cyan-text);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .body {
    padding-left: 22px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .out {
    font: 400 12.5px/20px var(--mono);
    color: var(--text-2);
    background: var(--code-box);
    border: 1px solid var(--line-soft);
    border-radius: var(--r-card);
    padding: 8px 12px;
    white-space: pre;
    overflow-x: auto;
  }
  .out .fail {
    color: var(--bad);
  }
  .checks {
    font: 400 12.5px/22px var(--mono);
    color: var(--text-2);
    min-width: 0;
  }
  .ck {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .okm,
  .badm {
    display: inline-block;
    width: 18px;
  }
  .okm {
    color: var(--ok);
  }
  .badm {
    color: var(--bad);
  }
  .why {
    color: var(--bad);
    padding-left: 18px;
  }
  .warnl {
    color: var(--warn-text);
  }
  .outfoot {
    display: flex;
    align-items: center;
    gap: 8px;
    font: 400 12.5px var(--font);
    color: var(--text-3);
  }
</style>
