<script lang="ts">
  // A reply's Markdown, drawn by appending while it streams (markdown.ts).
  // Links open in the browser through the backend; a code block's Copy
  // copies that block.
  import { getApp } from "../shell/app.svelte";
  import { wordsFlow, wordsRest } from "../../lib/ui/flowing";
  import { StreamMd } from "./markdown";

  let { text, done = true, class: cls = "" }: { text: string; done?: boolean; class?: string } = $props();
  const app = getApp();

  function draw(el: HTMLElement) {
    const md = new StreamMd(el);
    // A reply's words streaming in: the looping decorations rest meanwhile
    // (lib/ui/flowing.ts), and move again once it is done.
    let seen = -1;
    let flowing = false;
    $effect(() => {
      const t = text ?? "";
      md.update(t, done);
      if (!done && seen >= 0 && t.length > seen) {
        wordsFlow();
        flowing = true;
      } else if (done && flowing) {
        wordsRest();
        flowing = false;
      }
      seen = t.length;
    });
    return () => {
      if (flowing) wordsRest();
    };
  }

  function click(e: MouseEvent) {
    const t = e.target as HTMLElement;
    const a = t.closest("a[data-href]") as HTMLAnchorElement | null;
    if (a) {
      e.preventDefault();
      app.openExternal(a.dataset.href!);
      return;
    }
    if (t.closest("a")) {
      e.preventDefault();
      return;
    }
    const copy = t.closest("button.md-copy") as HTMLButtonElement | null;
    if (copy) {
      const code = copy.closest("figure")?.querySelector("code")?.textContent ?? "";
      void app.copy(code, `Copied code block ${copy.dataset.copy}`);
    }
  }
</script>

<div class={["md", cls]} {@attach draw} onclick={click} role="presentation"></div>

<style>
  .md {
    font: 400 var(--conv-size)/var(--conv-line) var(--font);
    color: var(--text);
    max-width: 72ch;
    overflow-wrap: anywhere;
    min-width: 0;
  }
  /* The blocks are spaced by the gap, not by a rule on the block before
     (.md-block + .md-block): with that rule each block a stream appends
     made the browser style every block of the reply again. */
  .md,
  .md :global(.md-block),
  .md :global(.md-tail) {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .md :global(.md-tail:empty) {
    display: none;
  }
  .md :global(p),
  .md :global(ul),
  .md :global(ol),
  .md :global(blockquote),
  .md :global(pre),
  .md :global(figure),
  .md :global(table) {
    margin: 0;
  }
  .md :global(h1) {
    font: 600 17px/24px var(--font);
    color: var(--accent);
    align-self: flex-start;
    padding-bottom: 4px;
    border-bottom: 1px solid var(--line);
  }
  .md :global(h2) {
    font: 600 15px/22px var(--font);
    color: var(--accent);
  }
  .md :global(h3),
  .md :global(h4),
  .md :global(h5),
  .md :global(h6) {
    font: 600 14px/22px var(--font);
  }
  .md :global(ul),
  .md :global(ol) {
    padding-left: 22px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .md :global(ul > li::marker) {
    color: var(--accent);
  }
  .md :global(ol > li::marker) {
    font-weight: 600;
    color: var(--text-2);
  }
  /* task boxes (design spec 7): an empty 12 px square in text-3, a done
     one the green check 14 (a disabled native box draws grey whatever its
     accent colour, and all but vanishes in light) */
  .md :global(li > input[type="checkbox"]) {
    appearance: none;
    width: 14px;
    height: 14px;
    margin: 0 6px 0 -20px;
    vertical-align: -2px;
    border-radius: 3px;
    outline: 1px solid var(--text-3);
    outline-offset: -2px;
    background: transparent;
  }
  .md :global(li > input[type="checkbox"]:checked) {
    outline: 0;
    background: var(--ok);
    mask: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 20 20' fill='none' stroke='black' stroke-width='1.8' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M4.5 10.5l3.5 3.5 7.5-8'/%3E%3C/svg%3E") center / 14px 14px no-repeat;
  }
  .md :global(li:has(> input[type="checkbox"])) {
    list-style: none;
  }
  .md :global(blockquote) {
    border-left: 2px solid var(--line);
    padding-left: 12px;
    font-style: italic;
    color: var(--text-2);
  }
  .md :global(hr) {
    width: 40%;
    border: 0;
    border-top: 1px solid var(--line);
    margin: 4px 0;
  }
  .md :global(del) {
    color: var(--text-3);
  }
  .md :global(a) {
    color: var(--cyan-text);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .md :global(:not(pre) > code) {
    font: 400 12.5px var(--mono);
    padding: 1px 5px;
    border-radius: var(--r-chip);
    background: var(--code-bg);
    color: var(--cyan-text);
  }
  .md :global(.md-code) {
    background: var(--code-box);
    border: 1px solid var(--line-soft);
    border-radius: var(--r-card);
    overflow: hidden;
  }
  .md :global(.md-code figcaption) {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    padding: 0 8px 0 12px;
    border-bottom: 1px solid var(--line-soft);
    font: 500 12px var(--font);
    color: var(--text-3);
  }
  .md :global(.md-copy) {
    margin-left: auto;
    height: 24px;
    padding: 0 8px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--text-2);
    font: 500 12px var(--font);
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .md :global(.md-copy:hover) {
    background: var(--surface-3);
    color: var(--text);
  }
  .md :global(.md-code pre) {
    padding: 12px;
    font: 400 12.5px/20px var(--mono);
    color: var(--syn-plain);
    overflow-x: auto;
  }
  .md :global(.md-table) {
    overflow-x: auto;
  }
  .md :global(table) {
    border-collapse: collapse;
    font-size: 13px;
  }
  .md :global(th) {
    font-weight: 600;
    text-align: left;
  }
  .md :global(th),
  .md :global(td) {
    padding: 6px 12px 6px 0;
    border-bottom: 1px solid var(--line-soft);
  }
  .md :global(.md-img) {
    color: var(--text-3);
  }
  .md :global(.md-caret) {
    display: inline-block;
    width: 2px;
    height: 16px;
    margin-left: 1px;
    vertical-align: -3px;
    background: var(--cyan);
  }
</style>
