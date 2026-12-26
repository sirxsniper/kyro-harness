<script lang="ts">
  // Find in this conversation (design spec 7, Ctrl F): every word typed, in
  // your messages and Kyro's replies, newest first; ↑ ↓ (or Enter, Shift
  // Enter) walk the results, the one picked flashes. The words found are
  // marked with the CSS Highlight API: no change to the conversation's DOM.
  import { Button, Icon } from "../../lib/ui";
  import type { Session } from "../../lib/session/store.svelte";
  import { getApp } from "../shell/app.svelte";

  let { session }: { session: Session } = $props();
  const app = getApp();
  let q = $state("");
  let at = $state(0);
  let input = $state<HTMLInputElement>();

  $effect(() => {
    input?.focus();
  });

  const words = $derived(q.trim().toLowerCase().split(/\s+/).filter(Boolean));
  const found = $derived.by(() => {
    if (!words.length) return [] as { id: string; who: string; text: string }[];
    const out: { id: string; who: string; text: string }[] = [];
    const items = session.t.items;
    for (let i = items.length - 1; i >= 0; i--) {
      const it = items[i];
      if (it.parent || (it.kind !== "user_message" && it.kind !== "assistant_message")) continue;
      const text = String((it.fields as { text?: string }).text ?? "");
      const low = text.toLowerCase();
      if (words.every((w) => low.includes(w))) out.push({ id: it.id, who: it.kind === "user_message" ? "You" : "Kyro", text });
    }
    return out;
  });

  $effect(() => {
    if (found.length && at < found.length) window.dispatchEvent(new CustomEvent("kd:reveal", { detail: { id: found[at].id } }));
  });

  // Mark the words in the conversation's text (CSS.highlights): every one
  // found softly, and the ones in the result picked ("2 of 4") strongly.
  $effect(() => {
    const ws = words;
    void found.length;
    const cur = found[at]?.id;
    const reg = (CSS as unknown as { highlights?: Map<string, unknown> }).highlights;
    const HL = (window as unknown as { Highlight?: new (...r: Range[]) => { priority: number } }).Highlight;
    if (!reg || !HL) return;
    const t = requestAnimationFrame(() => {
      const root = document.querySelector(".viewport .column");
      if (!root || !ws.length) {
        reg.delete("kd-find");
        reg.delete("kd-find-cur");
        return;
      }
      const curEl = cur ? root.querySelector(`[data-item="${CSS.escape(cur)}"]`) : null;
      const ranges: Range[] = [];
      const here: Range[] = [];
      const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
      for (let n = walker.nextNode(); n && ranges.length < 500; n = walker.nextNode()) {
        const low = (n.nodeValue ?? "").toLowerCase();
        const mine = !!curEl?.contains(n);
        for (const w of ws) {
          let i = low.indexOf(w);
          while (i >= 0 && ranges.length < 500) {
            const r = new Range();
            r.setStart(n, i);
            r.setEnd(n, i + w.length);
            (mine ? here : ranges).push(r);
            i = low.indexOf(w, i + w.length);
          }
        }
      }
      reg.set("kd-find", new HL(...ranges));
      const strong = new HL(...here);
      strong.priority = 1;
      reg.set("kd-find-cur", strong);
    });
    return () => cancelAnimationFrame(t);
  });

  $effect(() => () => {
    const reg = (CSS as unknown as { highlights?: Map<string, unknown> }).highlights;
    reg?.delete("kd-find");
    reg?.delete("kd-find-cur");
  });

  function step(d: number) {
    if (!found.length) return;
    at = (at + d + found.length) % found.length;
  }

  function key(e: KeyboardEvent) {
    if (e.key === "Enter") {
      e.preventDefault();
      step(e.shiftKey ? -1 : 1);
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      step(1);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      step(-1);
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      app.ui.find = false;
    }
  }
</script>

<div class="find" role="search">
  <Icon name="search" size={14} />
  <label class="field">
    <span class="sr-only">Search in this conversation</span>
    <input bind:this={input} bind:value={q} oninput={() => (at = 0)} onkeydown={key} placeholder="Search in this conversation" />
  </label>
  <span class="count tnum">{words.length ? (found.length ? `${found.length} found, newest first · ${at + 1} of ${found.length}` : "Nothing found") : ""}</span>
  <Button variant="icon" size="sm" icon="chevron-up" label="Newer result" disabled={!found.length} onclick={() => step(-1)} />
  <Button variant="icon" size="sm" icon="chevron-down" label="Older result" disabled={!found.length} onclick={() => step(1)} />
  <Button variant="icon" size="sm" icon="close" label="Close the search" onclick={() => (app.ui.find = false)} />
</div>

<style>
  .find {
    height: 40px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 12px 0 24px;
    border-bottom: 1px solid var(--line-soft);
    color: var(--text-3);
  }
  .field input {
    width: 200px;
    height: 28px;
    padding: 0 8px;
    border-radius: 6px;
    border: 1px solid var(--line-strong);
    background: var(--bg);
    color: var(--text);
    font: 400 13px var(--font);
    outline: 0;
  }
  .field input:focus {
    border-color: var(--cyan);
  }
  .count {
    font: 400 12.5px var(--font);
    color: var(--text-2);
    margin-right: auto;
  }
  :global(::highlight(kd-find)) {
    background-color: color-mix(in srgb, var(--warn) 28%, transparent);
    color: var(--text);
  }
  /* the words of the result picked */
  :global(::highlight(kd-find-cur)) {
    background-color: color-mix(in srgb, var(--cyan) 50%, transparent);
    color: var(--text);
  }
</style>
