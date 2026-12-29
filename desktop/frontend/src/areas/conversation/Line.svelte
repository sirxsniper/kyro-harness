<script lang="ts">
  // The items that stand on their own between turns (design spec 7): the
  // workflow's phase dividers, the compacted divider with its summary, a
  // reopened conversation in brief, a document shown before a question, a
  // command's output (a side answer as its card), "Goal met", an answered
  // question as one line, and the welcome of an empty session. Notices,
  // documents, "Goal met" and answered prompts are the prompts area's
  // components (they know the engine's boxes).
  import { Button, Chip, Icon, Tile, duration, tokens, windowSize } from "../../lib/ui";
  import type { HistoryMedia, Item, WorkflowFields } from "../../lib/contract";
  import type { Session } from "../../lib/session/store.svelte";
  import { getApp } from "../shell/app.svelte";
  import { DocumentCard, GoalMetCard, NoticeLine, ResolvedPrompt } from "../prompts";
  import Markdown from "./Markdown.svelte";
  import SongCard from "./SongCard.svelte";
  import { historyPicture, madeParts } from "./media";
  import UserMessage from "./UserMessage.svelte";
  import { blobUrl, guideText, shown, whole, isBlob } from "./text";
  import BenchCard from "../panel/bench/BenchCard.svelte";
  import { parseBenchCard } from "../panel/lib/bench";

  let { item, session }: { item: Item; session: Session } = $props();
  const app = getApp();
  const f = $derived(item.fields as Record<string, unknown>);
  let open = $state(false);
  let full = $state<string | undefined>();

  const phaseWord = (n: string) => n.replace(/_/g, " ").replace(/^./, (c) => c.toUpperCase());
  const mark = (s: string) => (s === "done" ? "✓" : s === "running" ? "●" : s === "stopped" ? "■" : s === "failed" ? "✗" : s === "skipped" ? "–" : "○");

  const wf = $derived(item.kind === "workflow" ? (f as unknown as WorkflowFields) : undefined);
  const wfLine = $derived.by(() => {
    if (!wf) return "";
    const ph = wf.phases ?? [];
    if (wf.state === "finished") {
      const took = ph.reduce((a, p) => a + (p.took_ms ?? 0), 0);
      return `✓ ${phaseWord(ph[ph.length - 1]?.name ?? "Final checks")} — ✓ Done${took ? " · " + duration(took) : ""}`;
    }
    if (wf.state === "stopped" || wf.state === "failed") {
      const at = ph.find((p) => p.state === "stopped" || p.state === "failed" || p.state === "running");
      return `■ Workflow ${wf.state} in ${phaseWord(at?.name ?? "")}${typeof wf.why === "string" ? " · " + wf.why : ""}`;
    }
    const cur = ph.findIndex((p) => p.state === "running");
    const prev = cur > 0 ? ph[cur - 1] : undefined;
    return `${prev ? `✓ ${phaseWord(prev.name)} — ` : ""}● ${phaseWord(ph[cur]?.name ?? ph[0]?.name ?? "Workflow")}${typeof wf.plan === "string" ? " · " + wf.plan : ""}`;
  });

  const resolved = $derived(f.resolved as { option_id?: string; text?: string; label?: string; dismissed?: boolean; by?: string } | undefined);

  const side = $derived(item.kind === "command_output" && /^\s*┌\s*side answer/.test(shown(f.text as string)));
  const sideText = $derived(
    side
      ? shown(f.text as string)
          .split("\n")
          .slice(1)
          .map((l) => l.replace(/^\s*[│└]\s?/, ""))
          .join("\n")
          .trim()
      : "",
  );

  // a one-line sentence (e.g. "Kyro carries on with what that work was
  // part of.") is a quiet line, not a command's output block
  const prose = $derived.by(() => {
    if (item.kind !== "command_output" || isBlob(f.text)) return "";
    const t = shown(f.text as string);
    // "Kyro carries on with what that work was part of." · "· Bypass on"
    return (/^[A-Z][^\n│┌└├]*[.!?]$/.test(t.trim()) || /^· [^\n]+$/.test(t.trim())) && !/^\s/.test(t) ? t.trim() : "";
  });

  // the side question itself (/btw), echoed as "› what time is it? · a side
  // question, not kept": your message, with that note under it
  const sideAsk = $derived.by(() => {
    if (item.kind !== "command_output" || isBlob(f.text)) return "";
    return /^\s*›\s+([\s\S]+?)\s+·\s+a side question, not kept\s*$/.exec(shown(f.text as string))?.[1] ?? "";
  });

  // The compacted divider says it in one line, "Conversation compacted ·
  // 6.7k → 7.6k tokens" (design spec 7); the engine's whole sentence ("At
  // 6.7k of 131.1k context: 3 earlier turns summarised into 62 tokens; the
  // last 7.5k tokens kept word for word.") goes in the summary's card.
  const kTok = (s: string) => {
    const m = /^([\d.]+)([kM]?)$/.exec(s);
    return m ? Number(m[1]) * (m[2] === "M" ? 1e6 : m[2] === "k" ? 1e3 : 1) : NaN;
  };
  const compactFigures = $derived.by(() => {
    if (item.kind !== "compacted") return "";
    const t = String(f.figures ?? "");
    const at = /^At ([\d.]+[kM]?) of /.exec(t);
    const into = / summarised into ([\d.]+[kM]?) tokens/.exec(t);
    const kept = /the last ([\d.]+[kM]?) tokens kept/.exec(t);
    if (!at || !into) return "";
    const before = kTok(at[1]);
    const after = kTok(into[1]) + (kept ? kTok(kept[1]) : 0);
    if (isFinite(before) && isFinite(after) && after < before) return `${tokens(before)} → ${tokens(after)} tokens`;
    // A short conversation can come out no smaller (the summary's head
    // names the files it touched): "6.7k → 7.6k" would read as compaction
    // growing it, so the line says what was summarised instead.
    const what = /: (.+?) summarised into ([\d.]+[kM]?) tokens/.exec(t);
    return what ? `${what[1]} into ${what[2]} tokens` : "";
  });

  // The bench's result card (the engine's box, read back into its parts);
  // the session's last one can be rated.
  const benchCard = $derived(item.kind === "command_output" && !isBlob(f.text) ? parseBenchCard(shown(f.text as string)) : undefined);
  const lastBench = $derived.by(() => {
    if (!benchCard) return false;
    const items = session.t.items;
    for (let k = items.length - 1; k >= 0; k--) {
      const it = items[k];
      if (it.kind !== "command_output") continue;
      const t = (it.fields as { text?: unknown }).text;
      if (!isBlob(t) && /^\s*╭[^\n]*\n[^\n]*BENCH/.test(shown(t as string))) return it.id === item.id;
    }
    return false;
  });

  async function showAll() {
    full = await whole(f.text as never);
  }
</script>

{#if item.kind === "notice"}
  <NoticeLine item={item as Item<"notice">} />
{:else if item.kind === "workflow"}
  <div class={["divider", { ok: wf?.state === "finished", warn: wf?.state === "stopped" || wf?.state === "failed" }]} data-kind="workflow">
    <span class="rule"></span><button type="button" onclick={() => app.openView("work", { item: item.id })}>{wfLine}</button><span class="rule"></span>
  </div>
{:else if item.kind === "workflow_phase"}
  <div class="quiet" data-kind="workflow_phase">{String(f.text ?? "")}</div>
{:else if item.kind === "compacted"}
  <div class="compacted" data-kind="compacted">
    <div class="divider" title={f.figures ? String(f.figures) : undefined}>
      <span class="rule"></span><span class="what"><Icon name="thinking" size={12} /><span class="cut">{String(f.title ?? "Conversation compacted")}{compactFigures ? " · " + compactFigures : ""}</span></span><span class="rule"></span>
    </div>
    <div class="card">
      <button type="button" class="sum" aria-expanded={open} onclick={() => (open = !open)}>
        <Icon name={open ? "chevron-down" : "chevron-right"} size={14} /><b>Summary</b>
      </button>
      {#if f.request}<div class="req">Working on: {String(f.request)}</div>{/if}
      {#if open}
        <div class="kd-unfold">
          {#if f.figures}<div class="figs">{String(f.figures)}</div>{/if}
          <Markdown text={shown(f.summary as string)} />
        </div>
      {/if}
    </div>
    <div class="quiet center">Kyro goes on from this summary</div>
  </div>
{:else if item.kind === "history"}
  {const turns = $derived((f.turns as { user: string; replies: string[]; tools: number; media?: HistoryMedia[] }[]) ?? [])}
  {const before = $derived((f.earlier_media as HistoryMedia[] | undefined) ?? [])}
  {const count = $derived(turns.length + Number(f.earlier ?? 0))}
  <div class="history" data-kind="history">
    <div class="divider"><span class="rule"></span><span>Reopened · {count} turn{count === 1 ? "" : "s"}</span><span class="rule"></span></div>
    {#if Number(f.earlier ?? 0) > 0}<div class="quiet center">{f.earlier} earlier turn{Number(f.earlier) === 1 ? "" : "s"} not shown</div>{/if}
    {#if before.length}
      <div class="hturn" data-kind="earlier_media">
        <div class="quiet">Earlier in this conversation</div>
        {@render made(before)}
      </div>
    {/if}
    {#each turns as t, i (i)}
      <div class="hturn">
        <div class="huser">{t.user}</div>
        <!-- Kyro's words as it wrote them: Markdown, its lines kept -->
        {#each t.replies as r, k (k)}<div class="hreply"><Tile size={16} /><Markdown text={r} /></div>{/each}
        {#if t.tools}<div class="quiet">{t.tools} tool call{t.tools === 1 ? "" : "s"}</div>{/if}
        {#if t.media?.length}{@render made(t.media)}{/if}
      </div>
    {/each}
  </div>
{:else if item.kind === "document"}
  <DocumentCard item={item as Item<"document">} {session} />
{:else if item.kind === "command_output"}
  {#if sideAsk}
    <UserMessage item={{ id: item.id, kind: "user_message", fields: { text: sideAsk, note: "a side question, not kept", from: "terminal" } } as Item<"user_message">} session={session.id} side />
  {:else if prose}
    <div class="quiet" data-kind="command_output">{prose}</div>
  {:else if benchCard}
    <BenchCard card={benchCard} {session} last={lastBench} />
  {:else if side}
    <div class="side" data-kind="side_answer">
      <div class="sidehead">Side answer · not in the conversation</div>
      <Markdown text={sideText} />
    </div>
  {:else}
    <div class="output" data-kind="command_output">
      <pre>{full ?? shown(f.text as string)}</pre>
      {#if isBlob(f.text) && full === undefined}<Button variant="ghost" size="sm" onclick={showAll}>Show all</Button>{/if}
    </div>
  {/if}
{:else if item.kind === "goal"}
  <GoalMetCard item={item as Item<"goal">} {session} />
{:else if item.kind === "welcome"}
  {const st = $derived(session.status)}
  <div class="welcome" data-kind="welcome">
    <span class="wtile"><Tile size={48} /></span>
    <h2>Ready when you are</h2>
    <p>Ask about this project, or ask for a change.</p>
    <div class="tips">
      <span><kbd>/</kbd> commands</span><span><kbd>@</kbd> attach a file</span><span><kbd>!</kbd> run a command</span>
      <span><kbd>Shift Enter</kbd> new line</span><span><kbd>Shift Tab</kbd> mode</span><span><kbd>Ctrl E</kbd> the work</span><span><kbd>Ctrl R</kbd> your messages</span>
    </div>
    {#if st}
      <div class="meta">
        {[st.model_name ? `${st.model_name}${st.provider ? " on " + st.provider : ""}` : "No model chosen", st.context_max ? `${windowSize(st.context_max)} context` : "", st.reasoning && st.reasoning !== "default" ? st.reasoning : ""].filter(Boolean).join(" · ")}
      </div>
      <div class="meta">{app.projectName(session)} · {st.mode === "ask" ? "Ask" : st.mode === "auto" ? "Auto" : "Bypass"}</div>
    {/if}
  </div>
{:else if resolved}
  <ResolvedPrompt {item} />
{:else if item.kind === "guide"}
  <!-- spec 7: sparkle + "guidance · the same command failed twice"; a subagent's with its role tag -->
  <div class="quiet guide">
    {#if f.sub}<Chip kind="role">{String(f.sub)}</Chip>{/if}<Icon name="sparkle" size={12} />{guideText(f.label as string | undefined)}
  </div>
{:else}
  <div class="quiet">{String(f.text ?? f.title ?? "")}</div>
{/if}

{#snippet made(list: HistoryMedia[])}
  <!-- What the turn's calls made (Kyro Cloud): pictures that open in the viewer over the conversation (an animation as its still), songs that play -->
  {const parts = $derived(madeParts(list))}
  {const pics = $derived(parts.pictures)}
  {#if pics.length}
    <div class={["hpics", app.prefs.pictureSize ?? "medium"]}>
      {#each pics as x, k (x.picture!.blob + k)}
        {#if app.prefs.pictures === false}
          <button type="button" class="pic-line" onclick={() => app.openPicture(session.id, x.picture!.blob, historyPicture(x))}><Icon name="image" size={12} />{x.name}{x.moving ? " · moving" : ""}</button>
        {:else}
          <button type="button" class="hpic" aria-label="Open the picture {x.name}{x.moving ? ' (it moves)' : ''}" onclick={() => app.openPicture(session.id, x.picture!.blob, historyPicture(x))}>
            <img src={blobUrl(x.picture!.blob)} alt={x.title || x.name} loading="lazy" decoding="async" />
            {#if x.moving}<span class="badge" aria-hidden="true">▶ moving</span>{/if}
          </button>
        {/if}
      {/each}
    </div>
  {/if}
  {#each parts.rows as x, k (k)}
    {#if x.kind === "song"}
      <SongCard compact clip={x.clip} mime={x.mime} title={x.title} style={x.style} lyrics={x.lyrics} path={x.path} name={x.name} durationMs={x.duration_ms} missing={x.missing} notLoaded={x.not_loaded} />
    {:else if x.missing}
      <div class="quiet">The picture file is no longer at {x.path || x.name}.</div>
    {:else if x.not_loaded}
      <div class="quiet">Older picture: {#if x.path}<button type="button" class="linkish" onclick={() => app.openPath(x.path!, "default")}>{x.name}</button>{:else}{x.name}{/if}</div>
    {/if}
  {/each}
{/snippet}

<style>
  .hpics {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .hpic {
    position: relative;
    padding: 0;
    border: 1px solid var(--line);
    border-radius: 8px;
    overflow: hidden;
    background: var(--surface-1);
  }
  .hpic img {
    display: block;
    max-height: 160px;
    max-width: min(100%, 320px);
    object-fit: contain;
  }
  .hpics.small .hpic img {
    max-height: 100px;
  }
  .hpics.large .hpic img {
    max-height: 260px;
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
  .pic-line,
  .linkish {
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
  .divider {
    display: flex;
    align-items: center;
    gap: 10px;
    font: 600 12px var(--font);
    color: var(--text-3);
  }
  .divider button {
    border: 0;
    background: transparent;
    padding: 0;
    font: inherit;
    color: inherit;
  }
  .divider button:hover {
    color: var(--text);
  }
  .divider.ok {
    color: var(--ok-text);
  }
  .divider.warn {
    color: var(--warn-text);
  }
  .rule {
    flex: 1;
    min-width: 24px;
    height: 1px;
    background: var(--line-soft);
  }
  .divider > span:not(.rule) {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  /* one line between its rules, however narrow the column */
  .divider .what {
    flex: 0 1 auto;
  }
  .cut {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .figs {
    font: 400 12.5px/18px var(--font);
    color: var(--text-3);
    margin-bottom: 6px;
  }
  .quiet {
    font: 400 12.5px/18px var(--font);
    color: var(--text-3);
  }
  .center {
    text-align: center;
  }
  .guide {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .compacted {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .card {
    background: var(--surface-2);
    border: 1px solid var(--line-soft);
    border-radius: var(--r-card);
    padding: 12px 14px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    font: 400 13px/20px var(--font);
  }
  .sum {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    border: 0;
    background: transparent;
    padding: 0;
    color: var(--text);
    font: 400 13px var(--font);
    align-self: flex-start;
  }
  .req {
    color: var(--text-2);
  }
  .history {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .hturn {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .huser {
    align-self: flex-end;
    max-width: 85%;
    background: var(--user);
    border: 1px solid var(--user-line);
    border-radius: 14px 14px 4px 14px;
    padding: 8px 12px;
    font-size: 13px;
    opacity: 0.85;
    /* your message's lines as you wrote them */
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .hreply {
    display: flex;
    gap: 10px;
    align-items: flex-start;
    color: var(--text-2);
    font-size: 13px;
    min-width: 0;
  }
  .hreply :global(.md) {
    flex: 1;
    color: var(--text-2);
  }
  /* a command's printed output: in the reply's column, in a quiet box */
  .output {
    margin-left: 32px;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 6px;
    min-width: 0;
  }
  .output pre {
    align-self: stretch;
    margin: 0;
    padding: 8px 12px;
    background: var(--code-box);
    border: 1px solid var(--line-soft);
    border-radius: var(--r-card);
    font: 400 12.5px/20px var(--mono);
    color: var(--text-2);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .side {
    background: var(--surface-1);
    border: 1px dashed var(--line);
    border-radius: var(--r-card);
    padding: 10px 14px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .sidehead {
    font: 600 12px var(--font);
    color: var(--text-3);
  }
  .welcome {
    margin: auto;
    padding: 48px 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    text-align: center;
  }
  .welcome h2 {
    font: 600 22px/28px var(--display);
    margin-top: 8px;
  }
  .welcome p {
    font-size: 14px;
    color: var(--text-2);
  }
  .tips {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 8px 14px;
    max-width: 520px;
    margin: 10px 0 6px;
    font-size: 12.5px;
    color: var(--text-2);
  }
  .tips span {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .meta {
    font-size: 12px;
    color: var(--text-3);
  }
  .wtile {
    display: inline-flex;
  }
  /* Little height left (a tall card docked over the composer, as the bench
     picker is): the welcome gives up its room, then its tips, then its
     tile, never its top under the session header. */
  @container conv (max-height: 400px) {
    .welcome {
      padding: 16px 0;
    }
  }
  @container conv (max-height: 320px) {
    .tips {
      display: none;
    }
  }
  @container conv (max-height: 220px) {
    .wtile {
      display: none;
    }
  }
</style>
