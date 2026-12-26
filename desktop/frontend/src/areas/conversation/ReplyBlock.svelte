<script lang="ts">
  // Kyro's part of a turn (design spec 7): the tile at its top, then its
  // thinking, its words, its tool rows, its task list and the turn's
  // footer. A reply that streams its reasoning as a leading <think> block
  // shows that as thinking too; a refusal shows only why.
  import { Button, Icon, Tile } from "../../lib/ui";
  import { getApp } from "../shell/app.svelte";
  import type { Item } from "../../lib/contract";
  import type { Session } from "../../lib/session/store.svelte";
  import type { Entry } from "./blocks";
  import Markdown from "./Markdown.svelte";
  import ReadsRow from "./ReadsRow.svelte";
  import Thinking from "./Thinking.svelte";
  import Todo from "./Todo.svelte";
  import ToolRow from "./ToolRow.svelte";
  import TurnEnd from "./TurnEnd.svelte";
  import WorkRow from "./WorkRow.svelte";
  import { splitThink } from "./text";

  let {
    entries,
    session,
    last = false,
    cont = false,
    newest = "",
  }: {
    entries: Entry[];
    session: Session;
    last?: boolean;
    cont?: boolean;
    /** The conversation's newest thought (an item id): the one Ctrl T opens. */
    newest?: string;
  } = $props();
  const app = getApp();

  /** The code blocks of a reply, for "Copy code". */
  function codeOf(text: string): string {
    return [...text.matchAll(/^\s{0,3}(`{3,}|~{3,})[^\n]*\n([\s\S]*?)^\s{0,3}\1\s*$/gm)].map((m) => m[2].replace(/\n$/, "")).join("\n\n");
  }

  // the engine's words already start "The model declined to answer: …"
  const declined = (why: string) => (/^the model declined/i.test(why) ? why : "The model declined: " + why);

  const tool = (e: Entry) => e.type === "reads" || (e.type === "item" && (e.item.kind === "tool_call" || e.item.kind === "agent" || e.item.kind === "job" || e.item.kind === "todo"));

  // A reply with no words once its turn is over (a model that wrote its
  // answer in its thinking): the thought shows folded whatever its length,
  // so what it wrote is a click away, beside the notice that says so.
  const said = (e: Entry) => {
    if (e.type !== "item" || e.item.kind !== "assistant_message") return false;
    const f = (e.item as Item<"assistant_message">).fields;
    return !!f.refusal || !!splitThink(f.text ?? "").reply.trim();
  };
  const wordless = $derived(!(last && session.status?.state === "working") && !entries.some((e) => tool(e) || said(e)));

  // A draft (Kyro asked for the reply again, and the reply after it says
  // it all again) folds to one line, open on a click.
  let draftsOpen = $state<Record<string, boolean>>({});
</script>

<div class="reply">
  <span class="mark">{#if !cont}<Tile size={20} />{:else}<span class="gap"></span>{/if}</span>
  <div class="body">
    {#each entries as e, i (e.type === "reads" ? "r" + e.id : e.item.id)}
      <div class={["entry", { tool: tool(e), tight: i > 0 && tool(e) && tool(entries[i - 1]) }]} data-item={e.type === "reads" ? e.id : e.item.id}>
        {#if e.type === "reads"}
          <ReadsRow items={e.items} session={session.id} />
        {:else if e.item.kind === "reasoning"}
          {@render thought(e.item as Item<"reasoning">)}
        {:else if e.item.kind === "assistant_message"}
          {@render words(e.item as Item<"assistant_message">)}
        {:else if e.item.kind === "tool_call"}
          <ToolRow item={e.item} session={session.id} recent={last} />
        {:else if e.item.kind === "todo"}
          <Todo item={e.item as Item<"todo">} />
        {:else if e.item.kind === "turn_end"}
          <TurnEnd item={e.item as Item<"turn_end">} {session} />
        {:else if e.item.kind === "agent" || e.item.kind === "job"}
          <WorkRow item={e.item} />
        {:else if e.item.kind === "guide"}
          {const g = $derived(e.item.fields as { label?: string; sub?: string })}
          <div class="guide"><Icon name="sparkle" size={12} />{#if g.sub}<span class="role">{g.sub}</span>{/if}{g.label ?? "guidance"}</div>
        {/if}
      </div>
    {/each}
  </div>
</div>

{#snippet thought(it: Item<"reasoning">)}
  <Thinking text={it.fields.text ?? ""} done={!!it.fields.done} tookMs={it.fields.took_ms} last={it.id === newest} shown={wordless} />
{/snippet}

{#snippet words(it: Item<"assistant_message">)}
  {#if it.fields.refusal}
    <div class="refusal"><Icon name="info" size={16} />{declined(it.fields.refusal)}</div>
  {:else if it.fields.draft && it.fields.done && !draftsOpen[it.id]}
    <button type="button" class="draft" aria-expanded="false" onclick={() => (draftsOpen[it.id] = true)}>
      <Icon name="file" size={14} /><span>A first draft of the reply below: Kyro asked for it again</span><Icon name="chevron-right" size={14} />
    </button>
  {:else}
    {const parts = $derived(splitThink(it.fields.text ?? ""))}
    {#if it.fields.draft && it.fields.done}
      <button type="button" class="draft" aria-expanded="true" onclick={() => (draftsOpen[it.id] = false)}>
        <Icon name="file" size={14} /><span>First draft</span><Icon name="chevron-down" size={14} />
      </button>
    {/if}
    {#if parts.think !== undefined}
      <Thinking text={parts.think} done={parts.closed} last={it.id === newest} />
    {/if}
    {#if parts.reply.trim() || (parts.think === undefined && !it.fields.done)}
      <Markdown text={parts.reply} done={!!it.fields.done} />
    {/if}
    {#if it.fields.done && parts.reply.trim()}
      <div class="acts">
        <Button variant="ghost" size="sm" icon="copy" iconSize={12} onclick={() => app.copy(parts.reply)}>Copy</Button>
        {#if /^\s{0,3}(`{3,}|~{3,})/m.test(parts.reply)}
          <Button variant="ghost" size="sm" icon="code" iconSize={12} onclick={() => app.copy(codeOf(parts.reply), "Copied the code")}>Copy code</Button>
        {/if}
      </div>
    {/if}
  {/if}
{/snippet}

<style>
  .reply {
    display: flex;
    gap: 12px;
    min-width: 0;
  }
  .mark {
    flex: none;
    padding-top: 1px;
    height: 22px;
  }
  .gap {
    display: block;
    width: 20px;
  }
  .body {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .entry + .entry {
    margin-top: 12px;
  }
  .entry.tight {
    margin-top: 0;
  }
  .guide {
    display: flex;
    align-items: center;
    gap: 6px;
    font: 400 12.5px/18px var(--font);
    color: var(--text-3);
    padding-left: 22px;
  }
  .role {
    font: 500 12px/18px var(--font);
    color: var(--purple);
    background: var(--ultra-bg);
    border-radius: 4px;
    padding: 0 5px;
  }
  .entry {
    position: relative;
  }
  .draft {
    align-self: flex-start;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 28px;
    padding: 0 10px 0 8px;
    margin-left: -8px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--text-3);
    font: 500 13px var(--font);
  }
  .draft:hover {
    background: var(--surface-1);
    color: var(--text-2);
  }
  /* over the empty end of the reply's last line: no room taken */
  .acts {
    position: absolute;
    right: 0;
    bottom: -2px;
    display: flex;
    gap: 2px;
    background: var(--bg);
    border-radius: 8px;
    opacity: 0;
    transition: opacity 120ms;
  }
  .entry:hover .acts,
  .acts:focus-within {
    opacity: 1;
  }
  .acts :global(button) {
    height: 24px;
    font-size: 12px;
  }
  .refusal {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    font: 400 13px/20px var(--font);
    color: var(--text-2);
  }
</style>
