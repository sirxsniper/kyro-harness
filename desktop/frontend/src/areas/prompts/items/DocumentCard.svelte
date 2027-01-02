<script lang="ts">
  // The document shown before a question (design spec 7, Document card): a
  // PLAN (its sections side by side with their titles, as the board draws
  // it; its Checklist section as the list Kyro will lock), a GOAL and its
  // success criteria, a change of CHECKS (now and proposed), an import's preview as written (the one code block the
  // engine sends it as: what its hooks run, long lines wrapped so nothing
  // hides off to the side), or any other text as Markdown. The
  // conversation draws `document` items with it.
  import type { Item, TextOrBlob } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";
  import Icon from "../Icon.svelte";
  import Markdown from "./Markdown.svelte";
  import ChecklistBox from "./ChecklistBox.svelte";
  import { checklistBox } from "../../panel/lib/checklist";
  import { promptsBackend } from "../app";
  import { checksDoc, goalDoc, planSections, questionParts, verbatimDoc } from "../logic";

  let { item, session }: { item: Item<"document">; session?: Session } = $props();

  const f = $derived(item.fields);
  const text = $derived(textOf(f.text));
  const header = $derived((f.header ?? "").trim());
  const kind = $derived(header.toLowerCase());
  const plan = $derived(kind === "plan" ? planSections(text) : undefined);
  const goal = $derived(kind === "goal" ? goalDoc(text) : undefined);
  const checks = $derived(kind === "checks" ? checksDoc(text) : undefined);
  const verbatim = $derived(plan || goal || checks ? undefined : verbatimDoc(text));
  // A plan's file, from the question asked under it ("Approve this plan (…)?").
  const path = $derived.by(() => {
    if (kind !== "plan" || !session) return "";
    const q = session.t.items.find((it) => it.kind === "question" && (it.fields as { document?: string }).document === item.id);
    return q ? questionParts((q as Item<"question">).fields).path : "";
  });
  const folder = $derived(session?.status?.folder || session?.info.folder || "");
  let all = $state(false);
  let body = $state<HTMLElement>();
  let tall = $state(false);

  $effect(() => {
    void text;
    if (body) tall = body.scrollHeight > body.clientHeight + 4;
  });

  function textOf(t: TextOrBlob | undefined): string {
    if (!t) return "";
    return typeof t === "string" ? t : (t.preview ?? "");
  }

  async function openPlan() {
    if (!path) return;
    const b = await promptsBackend();
    await b.openPath({ path, how: "editor", root: folder }).catch(() => {});
  }
</script>

<article class="doc" data-kdp="document" aria-label={header ? `${header}${path ? ": " + path : ""}` : "Document"}>
  {#if !goal}
    <div class="bar">
      <span class="kdp-caption">{header ? header.toUpperCase() : "DOCUMENT"}</span>
      {#if path}<code class="path">{path}</code>{/if}
      {#if path}
        <button type="button" class="kdp-btn ghost small open" onclick={openPlan}><Icon name="external" size={14} />Open in editor</button>
      {/if}
    </div>
  {/if}
  <div class={["body", { all }]} bind:this={body}>
    {#if plan}
      {#if plan.title}<h3 class="title">{plan.title}</h3>{/if}
      <dl class="sections">
        {#each plan.sections as s, i (i)}
          {const box = $derived(checklistBox(s.name, s.body))}
          {#if box}
            <dt>Checklist<span class="lock">{box.locked ? "locked" : "locks when you approve"}</span></dt>
            <dd><ChecklistBox {box} /></dd>
          {:else}
            <dt>{s.name}</dt>
            <dd><Markdown text={s.body} compact /></dd>
          {/if}
        {/each}
      </dl>
    {:else if goal}
      <div class="goal-head"><span class="kdp-caption">GOAL</span><span class="goal-text">{goal.goal}</span></div>
      {#if goal.criteria.length}
        <div class="crit-cap">Success criteria</div>
        <ol class="criteria">
          {#each goal.criteria as c, i (i)}
            <li><span class="n">{i + 1}</span><code class="kdp-code">{c.check}</code>{#if c.proves}<span class="proves">{" — " + c.proves}</span>{/if}</li>
          {/each}
        </ol>
      {/if}
    {:else if checks}
      <div class="checks">
        <div>
          <div class="crit-cap">Now</div>
          <ol class="list">{#each checks.now as c, i (i)}<li><span class="n">{i + 1}</span><code>{c}</code></li>{/each}</ol>
        </div>
        <div>
          <div class="crit-cap">Proposed</div>
          <ol class="list">{#each checks.proposed as c, i (i)}<li class={{ new: !checks.now.includes(c) }}><span class="n">{i + 1}</span><code>{c}</code></li>{/each}</ol>
        </div>
      </div>
    {:else if verbatim !== undefined}
      <pre class="verbatim">{verbatim}</pre>
    {:else}
      <Markdown {text} />
    {/if}
  </div>
  {#if tall || all}
    <button type="button" class="kdp-btn ghost small more" aria-expanded={all} onclick={() => (all = !all)}>{all ? "Show less" : "Show all"}</button>
  {/if}
</article>

<style>
  .doc {
    container-type: inline-size;
    background: var(--surface-2);
    border: 1px solid var(--line-soft);
    border-radius: var(--r-card);
    display: flex;
    flex-direction: column;
    overflow: hidden;
    color: var(--text);
  }
  .bar {
    height: 36px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 0 6px 0 14px;
    border-bottom: 1px solid var(--line-soft);
  }
  .path {
    min-width: 0;
    font: 400 12px var(--mono);
    color: var(--text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .open {
    margin-left: auto;
  }
  .body {
    padding: 12px 16px 14px;
    display: flex;
    flex-direction: column;
    gap: 10px;
    max-height: 420px;
    overflow-y: auto;
  }
  .body.all {
    max-height: none;
  }
  .verbatim {
    margin: 0;
    font: 400 12.5px/20px var(--mono);
    color: var(--text);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .title {
    margin: 0;
    align-self: flex-start;
    padding-bottom: 4px;
    border-bottom: 1px solid var(--line);
    font: 600 17px/24px var(--font);
    color: var(--accent-text);
  }
  .sections {
    margin: 0;
    display: grid;
    grid-template-columns: 150px minmax(0, 1fr);
    gap: 6px 16px;
    font: 400 13px/20px var(--font);
  }
  dt {
    font-weight: 600;
    color: var(--accent-text);
  }
  dd {
    margin: 0;
  }
  dt .lock {
    display: block;
    font: 400 12px/18px var(--font);
    color: var(--text-3);
  }
  .goal-head {
    display: flex;
    gap: 10px;
    align-items: baseline;
  }
  .goal-text {
    font: 600 14px/20px var(--font);
  }
  .crit-cap {
    font: 600 11px/16px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
    margin-bottom: 4px;
  }
  .criteria,
  .list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font: 400 13px/20px var(--font);
  }
  .criteria li,
  .list li {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0 8px;
  }
  .n {
    min-width: 14px;
    font: 600 13px var(--font);
    color: var(--text);
  }
  .list .n {
    font: 400 12px var(--mono);
    color: var(--text-3);
  }
  .list code {
    font: 400 13px var(--mono);
  }
  .list li.new code {
    color: var(--ok-text);
  }
  .proves {
    color: var(--text);
  }
  .criteria .kdp-code {
    padding: 0;
    background: transparent;
    font-size: 13px;
  }
  .checks {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 16px;
  }
  .more {
    align-self: flex-start;
    margin: 0 10px 10px;
  }
  @container (max-width: 520px) {
    .sections,
    .checks {
      grid-template-columns: minmax(0, 1fr);
    }
    dd {
      margin-bottom: 6px;
    }
  }
</style>
