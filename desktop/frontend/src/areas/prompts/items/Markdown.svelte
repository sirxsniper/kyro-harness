<script lang="ts">
  // A small, safe Markdown view for the documents shown before a question
  // (a plan, a goal's criteria, a change of checks): headings, paragraphs,
  // lists, code, quotes and rules, all drawn as text. Links open in the
  // browser through the backend (http, https, mailto only).
  import { mdBlocks, type Inline } from "../logic";
  import { promptsBackend } from "../app";

  let { text, compact = false }: { text: string; compact?: boolean } = $props();
  const blocks = $derived(mdBlocks(text));

  async function open(e: MouseEvent, href: string | undefined) {
    e.preventDefault();
    if (!href || !/^(https?:|mailto:)/i.test(href)) return;
    const b = await promptsBackend();
    await b.openExternal(href).catch(() => {});
  }
</script>

{#snippet line(parts: Inline[])}
  {#each parts as p, i (i)}
    {#if p.t === "code"}<code class={["kdp-code", { tight: /^[:;,.)!?]/.test(parts[i + 1]?.text ?? "") }]}>{p.text}</code>{:else if p.t === "b"}<strong>{p.text}</strong>{:else if p.t === "i"}<em>{p.text}</em>{:else if p.t === "link"}<a href={p.href} title={p.href} onclick={(e) => open(e, p.href)}>{p.text}</a>{:else}{p.text}{/if}
  {/each}
{/snippet}

<div class={["md", { compact }]}>
  {#each blocks as b, i (i)}
    {#if b.t === "h"}
      {#if b.level === 1}<h3 class="h1">{@render line(b.text)}</h3>{:else if b.level === 2}<h4 class="h2">{@render line(b.text)}</h4>{:else}<h5 class="h3">{@render line(b.text)}</h5>{/if}
    {:else if b.t === "p"}
      <p>{@render line(b.text)}</p>
    {:else if b.t === "ul"}
      <ul>{#each b.items as it, j (j)}<li>{@render line(it)}</li>{/each}</ul>
    {:else if b.t === "ol"}
      <ol start={b.start}>{#each b.items as it, j (j)}<li>{@render line(it)}</li>{/each}</ol>
    {:else if b.t === "code"}
      <pre><code>{b.text}</code></pre>
    {:else if b.t === "quote"}
      <blockquote>{@render line(b.text)}</blockquote>
    {:else if b.t === "rule"}
      <hr />
    {/if}
  {/each}
</div>

<style>
  .md {
    display: flex;
    flex-direction: column;
    gap: 8px;
    font: 400 13.5px/21px var(--font);
    color: var(--text);
    overflow-wrap: anywhere;
  }
  .md.compact {
    gap: 4px;
    font-size: 13px;
    line-height: 20px;
  }
  .h1 {
    margin: 0;
    align-self: flex-start;
    padding-bottom: 4px;
    border-bottom: 1px solid var(--line);
    font: 600 17px/24px var(--font);
    color: var(--accent-text);
  }
  .h2 {
    margin: 4px 0 0;
    font: 600 15px/22px var(--font);
    color: var(--accent-text);
  }
  .h3 {
    margin: 2px 0 0;
    font: 600 14px/20px var(--font);
  }
  p {
    margin: 0;
  }
  ul,
  ol {
    margin: 0;
    padding-left: 20px;
  }
  ul li::marker {
    color: var(--accent);
  }
  ol li::marker {
    font-weight: 600;
  }
  pre {
    margin: 0;
    padding: 10px 12px;
    background: var(--code-box);
    border: 1px solid var(--line-soft);
    border-radius: var(--r-card);
    font: 400 12.5px/20px var(--mono);
    color: var(--syn-plain);
    overflow-x: auto;
  }
  blockquote {
    margin: 0;
    padding-left: 12px;
    border-left: 2px solid var(--line);
    font-style: italic;
    color: var(--text-2);
  }
  hr {
    width: 40%;
    margin: 4px 0;
    border: 0;
    border-top: 1px solid var(--line);
  }
  a {
    color: var(--cyan-text);
  }
  .kdp-code {
    font-size: 12px;
    padding: 1px 4px;
  }
  /* a chip right before punctuation ("`git --version`: git runs") keeps
     the punctuation close: its faint background made the padding read as
     a stray space */
  .kdp-code.tight {
    padding-right: 1px;
  }
</style>
