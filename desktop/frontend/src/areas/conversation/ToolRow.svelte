<script lang="ts">
  // A tool call row (design spec 4, 7): ⚑ when flagged, the tool's icon in
  // its colour, its label and what it worked on, its result (exit code,
  // +N −N, a count), danger chips, its time or a spinner; it folds open to
  // its diff, its output, its pictures. A running command shows its time
  // ticking and its last two lines; a failure its reason. Ctrl O on the row
  // opens the output viewer.
  import { Button, Chip, Icon, Spinner, duration, toolLook } from "../../lib/ui";
  import type { AudioClipRef, BlobRef, Item, ToolCallFields } from "../../lib/contract";
  import { getApp } from "../shell/app.svelte";
  import { clock } from "../shell/clock.svelte";
  import Diff from "./Diff.svelte";
  import Markdown from "./Markdown.svelte";
  import SongCard from "./SongCard.svelte";
  import { copyOf, picturePaths, rowPicture } from "./media";
  import { blobUrl, commandLines, failLine, linesOf, shown } from "./text";
  import { phaseName } from "../panel/lib/format";

  let {
    item,
    session,
    recent = false,
    answered = false,
  }: {
    item: Item;
    session: string;
    recent?: boolean;
    /** The question this call asked stands answered under it (ask_user: its line says the answer). */
    answered?: boolean;
  } = $props();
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
  // A command's reason under the row is what it printed: the row already
  // says "exit 3" and the time, and the shell tool's framing for the model
  // (exit_code: 3, stdout:, "The command failed. …") is not shown.
  const reason = $derived.by(() => {
    const lines = (f.reason ?? "").split("\n").filter((l) => l.trim());
    if (f.family !== "command") return lines.slice(0, 2);
    const own = lines.filter((l) => !/^\s*exit -?\d+(?:\s*·\s*\d+(?:\.\d+)?\s*(?:ms|s|m))?\s*$/.test(l));
    return commandLines(own.join("\n"), true).slice(0, 2);
  });
  // A command's preview holds its output lines only (design spec 4): the
  // row already says the exit code, and what the shell tool adds for the
  // model stays in the output viewer. One that printed nothing still opens,
  // to say so, with Open output.
  const command = $derived(f.family === "command" && f.result_format !== "markdown" && /^exit_code:/.test(resultText));
  const allOut = $derived(command ? commandLines(resultText, f.status === "error" || (exit ?? 0) !== 0) : linesOf(resultText));
  const hasBody = $derived(!!f.diff || allOut.length > 0 || (!!resultText && f.result_format === "markdown") || (command && !live));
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
  const open = $derived(userOpen ?? (((f.status === "error" || f.status === "attention") && hasBody) || (recent && !!f.diff && f.status === "done")));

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
    // a question left unanswered: the engine's words to the model ("(the
    // user did not answer; use a sensible default…)") say "skipped" here
    if (f.name === "ask_user" && /^(?:→\s*)?\(the user did not answer\b/i.test(d.trim())) d = "skipped";
    // the answer's own line under the row says it ("You answered: Red")
    if (f.name === "ask_user" && answered && f.status === "done") d = "";
    return phases(d.replace(/^[\s·]+|[\s·]+$/g, ""));
  });
  // A workflow's phases by their names ("fix → Final checks"), not the engine's ids.
  function phases(s: string): string {
    return f.name === "workflow" ? s.replace(/\b(build|critique|review|fix|final_checks|done)\b/g, (m) => phaseName(m)) : s;
  }
  const summary = $derived(phases(f.summary ?? ""));

  // The workflow tool's row in words: what the call did, not its action
  // verb in mono ("Workflow started · build · .kyro/plans/flow.md",
  // "Workflow criteria agreed · 1 criterion", "Workflow checks changed").
  const flow = $derived.by(() => {
    if (f.name !== "workflow" || f.status === "writing") return undefined;
    const input = (f.input ?? {}) as { action?: unknown; phase?: unknown };
    const action = typeof input.action === "string" ? input.action : (f.summary ?? "").split(/\s/)[0];
    const d = (f.display ?? "").trim();
    const ok = f.status === "done";
    switch (ok ? action : "") {
      case "start":
        return d ? "started · " + d : "started";
      case "agree":
        return /^agreed\b/.test(d) ? "criteria " + d : d || "criteria agreed";
      case "checks":
        return d || "checks changed";
      case "advance": {
        const to = typeof input.phase === "string" && input.phase ? input.phase : d;
        return to ? "on to " + phaseName(to) : "moved on";
      }
      case "stop":
        return d || "stopped";
    }
    return [action, d].filter(Boolean).join(" · ");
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

  const outLines = $derived(allOut.slice(0, 12));
  // Checks as lines (design spec 7): ✓ passed, ✗ failed with up to two
  // lines of why under it in red (the second only when it names a failure
  // too), ■ stopped; the rest of the output in the
  // second text colour. The engine's closing words to the model ("Verify
  // failed. Fix the failures above, then run verify again.") are not shown.
  const checkRows = $derived.by(() => {
    const rows: { kind: "ok" | "fail" | "stop" | "why" | "plain"; text: string }[] = [];
    let why = 0;
    for (const l of outLines) {
      const t = l.trimStart();
      if (/^Verify\b.*\brun verify again\b/i.test(t)) continue;
      if (/^(✓|ok\b|PASS)/.test(t)) {
        rows.push({ kind: "ok", text: t.replace(/^✓\s*/, "") });
        why = 0;
      } else if (/^(✗|✕|×|FAIL|not ok)/.test(t)) {
        rows.push({ kind: "fail", text: t.replace(/^[✗✕×]\s*/, "") });
        why = 2;
      } else if (/^(■|stopped)/.test(t)) {
        rows.push({ kind: "stop", text: t });
        why = 0;
      } else if (why > 0 && t) {
        // the first line under a failure is its why; a second one only when
        // it says a failure too (not the usage text a program prints after)
        const reason = why === 2 || failLine(t) || /\b(error|expected|unknown|not found|no such|cannot|failed)\b/i.test(t);
        rows.push(reason ? { kind: "why", text: t } : { kind: "plain", text: l });
        why = reason ? why - 1 : 0;
      } else rows.push({ kind: "plain", text: l || " " });
    }
    // no blank lines left trailing where the closing words were
    while (rows.length && rows[rows.length - 1].kind === "plain" && !rows[rows.length - 1].text.trim()) rows.pop();
    return rows;
  });
  const moreOut = $derived(Math.max(0, allOut.length - 12));
  const images = $derived((f.images ?? []) as BlobRef[]);
  // What a Kyro Cloud call made (family media): its pictures open in the
  // viewer over the conversation (an animation shows its still here and
  // plays there; the conversation stays as it is, a song plays on), each
  // with Open, Save a copy… and Show in folder; its songs play in a card.
  const media = $derived(f.family === "media");
  const songs = $derived((f.audio ?? []) as AudioClipRef[]);
  const picPaths = $derived(picturePaths(f));
  const moving = (i: number): BlobRef | null | undefined => f.moving?.[i];
  function openPic(im: BlobRef, i: number) {
    if (media) app.openPicture(session, im.blob, rowPicture(f, im, i));
    else if (!f.link) app.openView("pictures", { item: im.blob });
    else app.openPath(f.link, "default");
  }
  async function saveCopy(im: BlobRef, i: number) {
    try {
      const to = await app.backend.saveBlob(copyOf(f, im, i)); // an animation: the GIF, not its still
      if (to) app.toast({ level: "ok", title: "Saved to " + to });
    } catch (e) {
      app.toast({ level: "error", title: "The copy was not saved", body: e instanceof Error ? e.message : String(e) });
    }
  }
</script>

<div class={["tool", { live }]} data-kind="tool_call" data-status={f.status}>
  <button type="button" class="head" aria-expanded={hasBody ? open : undefined} onclick={() => hasBody && (userOpen = !open)} onkeydown={key}>
    <span class="flag">{#if flagged}<Icon name="flag" size={14} style="color: {f.unasked ? 'var(--unasked-flag)' : 'var(--orange)'}" />{/if}</span>
    <Icon name={look.icon} size={16} style="color: {look.color}; flex: none" />
    {#if f.sub}<Chip kind="role">{f.sub}</Chip>{/if}
    <span class="label">{label}</span>
    {#if flow !== undefined}
      {#if flow}<span class="res disp flow">{flow}</span>{/if}
    {:else if summary}<span class="sum">{summary}</span>{/if}
    {#if f.status === "writing"}
      <span class="res">· {(f.size ?? 0) >= 1000 ? ((f.size ?? 0) / 1000).toFixed(1) + "k" : (f.size ?? 0)} characters so far</span>
    {:else}
      {#if counts}
        <span class="res">·</span>
        {#if f.removed === 0 && f.added && f.family === "write"}
          <span class="res">new,</span><span class="add tnum">+{f.added}</span><span class="res">{f.added === 1 ? "line" : "lines"}</span>
        {:else}
          {#if f.added}<span class="add tnum">+{f.added}</span>{/if}
          {#if f.removed}<span class="del tnum">−{f.removed}</span>{/if}
        {/if}
      {/if}
      {#if exit !== undefined}<span class="res">·</span><span class={exit === 0 ? "add" : "del"}>exit {exit}</span>{/if}
      {#if display && flow === undefined}<span class="res disp" title={display.length > 60 ? display : undefined}>· {display}</span>{/if}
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
        <button type="button" class="pic-line" onclick={() => openPic(im, i)}>
          <Icon name="image" size={12} />{im.name ?? im.alt ?? `Picture ${i + 1}`}{#if moving(i)}<span class="mv">· moving</span>{/if}
        </button>
      {/each}
    </div>
  {:else if images.length}
    <div class={["pics", app.prefs.pictureSize ?? "medium", { made: media }]}>
      {#each images as im, i (im.blob)}
        <div class="picwrap">
          <button type="button" class="pic" aria-label="Open the picture{im.name ? ' ' + im.name : ''}{moving(i) ? ' (it moves)' : ''}" onclick={() => openPic(im, i)}>
            <img src={blobUrl(im.blob)} alt={im.alt ?? im.name ?? "A picture the tool took"} loading="lazy" decoding="async" />
            {#if moving(i)}<span class="badge" aria-hidden="true">▶ moving</span>{/if}
          </button>
          {#if media}
            <div class="picacts">
              {#if picPaths[i] || f.link}<Button variant="ghost" size="sm" icon="external" onclick={() => app.openPath(picPaths[i] ?? f.link!, "default")}>Open</Button>{/if}
              <Button variant="ghost" size="sm" icon="export" onclick={() => saveCopy(im, i)}>Save a copy…</Button>
              {#if picPaths[i]}<Button variant="ghost" size="sm" icon="folder" onclick={() => app.openPath(picPaths[i], "reveal")}>Show in folder</Button>{/if}
            </div>
          {/if}
        </div>
      {/each}
    </div>
  {/if}
  {#if songs.length}
    <div class="songs">
      {#each songs as c, i (c.clip?.blob ?? i)}
        <SongCard clip={c.clip} mime={c.mime} title={c.title} style={c.style} lyrics={c.lyrics} path={c.path} durationMs={c.duration_ms} />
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
          {#each checkRows as r, i (i)}
            {#if r.kind === "ok"}<div class="ck"><span class="okm">✓</span>{r.text}</div>
            {:else if r.kind === "fail"}<div class="ck"><span class="badm">✗</span>{r.text}</div>
            {:else if r.kind === "stop"}<div class="ck warnl">{r.text}</div>
            {:else if r.kind === "why"}<div class="ck why">{r.text}</div>
            {:else}<div class="ck" data-line={i}>{r.text}</div>{/if}
          {/each}
        </div>
        <div class="outfoot">
          {#if moreOut}<span>… {moreOut} more lines</span>{/if}
          <Button variant="ghost" size="sm" kbd="Ctrl+O" onclick={openOutput}>Open output</Button>
        </div>
      {:else if outLines.length}
        <div class="out" role="log">
          {#each outLines as l, i (i)}<div class={{ fail: failing(l) }}>{l || " "}</div>{/each}
        </div>
        <div class="outfoot">
          {#if moreOut}<span>… {moreOut} more lines</span>{/if}
          <Button variant="ghost" size="sm" kbd="Ctrl+O" onclick={openOutput}>Open output</Button>
        </div>
      {:else if command}
        <div class="out none">No output</div>
        <div class="outfoot">
          <Button variant="ghost" size="sm" kbd="Ctrl+O" onclick={openOutput}>Open output</Button>
        </div>
      {/if}
    </div>
  {/if}
</div>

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
  /* what the call worked on keeps its room before the result does: a long
     result ends in "…" first, then the summary (in a phone-narrow window,
     so the row never runs past the column) */
  .sum {
    font: 400 12.5px var(--mono);
    color: var(--text);
    flex: 0 1 auto;
    max-width: 60%;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .res {
    white-space: nowrap;
    flex: none;
  }
  /* What the call came to takes the room the call's own words leave: a long
     one (a check's failure) is cut first, never the summary to "the pr…". */
  .head > .res.disp {
    flex: 0 1000 auto;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .flow {
    color: var(--text);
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
  .picwrap {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
    min-width: 0;
    max-width: 100%;
  }
  .pic {
    position: relative;
  }
  .badge {
    position: absolute;
    left: 6px;
    bottom: 6px;
    padding: 1px 6px;
    border-radius: 999px;
    font: 600 11px/16px var(--font);
    color: #fff;
    background: rgba(0, 0, 0, 0.62);
  }
  .mv {
    margin-left: 4px;
    color: var(--text-3);
    text-decoration: none;
  }
  .picacts {
    display: flex;
    flex-wrap: wrap;
    gap: 2px;
    margin-left: -8px;
  }
  .songs {
    padding-left: 22px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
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
    /* a long line wraps (as the terminal's preview does), never cut unseen */
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .out .fail {
    color: var(--bad);
  }
  .out.none {
    color: var(--text-3);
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
