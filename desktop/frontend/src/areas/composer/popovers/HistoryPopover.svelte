<script lang="ts">
  // Messages you sent here (design spec 6e, Ctrl R): every message sent in
  // this project, newest first, searched as you type; Enter puts one in the
  // box.
  import { onMount } from "svelte";
  import type { Completion } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";
  import Icon from "../../../lib/ui/Icon.svelte";
  import { host } from "../host.svelte";

  let { session, folder, onpick }: { session: Session; folder: string; onpick: (text: string) => void } = $props();

  const uid = Math.random().toString(36).slice(2, 8);
  let q = $state("");
  let input = $state<HTMLInputElement>();
  let rows = $state<Completion[]>([]);
  let sel = $state(0);
  let ready = $state(false);

  onMount(() => input?.focus());

  let n = 0;
  $effect(() => {
    const query = q.trim();
    const mine = ++n;
    const t = setTimeout(async () => {
      try {
        const got = await host.backend.complete(session.id, "history", query);
        if (mine === n) {
          rows = got.filter((r) => !query || r.value.toLowerCase().includes(query.toLowerCase()));
          sel = 0;
        }
      } catch {
        if (mine === n) rows = [];
      } finally {
        if (mine === n) ready = true;
      }
    }, query ? 80 : 0);
    return () => clearTimeout(t);
  });

  function key(e: KeyboardEvent) {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (rows.length) sel = (sel + (e.key === "ArrowDown" ? 1 : -1) + rows.length) % rows.length;
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (rows[sel]) onpick(rows[sel].value);
    }
  }
</script>

<label class="search">
  <Icon name="search" size={16} />
  <span class="sr-only">Search your messages in {folder}</span>
  <input
    bind:this={input}
    bind:value={q}
    placeholder="Search your messages in {folder}"
    role="combobox"
    aria-expanded={rows.length > 0}
    aria-controls="kdc-hist-{uid}"
    aria-activedescendant={rows.length ? `kdc-hist-${uid}-${sel}` : undefined}
    onkeydown={key} />
  {#if q.trim() && ready}<span class="found">{rows.length} found</span>{/if}
</label>
<div class="list kd-thin-scroll" role="listbox" id="kdc-hist-{uid}" aria-label="Your messages">
  {#each rows as r, i (i)}
    <!-- svelte-ignore a11y_click_events_have_key_events (the field's keys drive the list) -->
    <div
      role="option"
      id="kdc-hist-{uid}-{i}"
      tabindex="-1"
      aria-selected={i === sel}
      class={["row", { on: i === sel }]}
      onmousedown={(e) => e.preventDefault()}
      onclick={() => onpick(r.value)}
      onmousemove={() => (sel = i)}>
      {#if r.detail || (r.label && r.label !== r.value)}
        <span class="top"><span class="where">{r.label && r.label !== r.value ? r.label : ""}</span><span class="when">{r.detail ?? ""}</span></span>
      {/if}
      <span class="text">{r.value}</span>
    </div>
  {:else}
    {#if ready}<p class="none">{q.trim() ? `No message you sent holds “${q.trim()}”.` : "You have not sent a message here yet."}</p>{/if}
  {/each}
</div>
<p class="foot">↑↓ choose · Enter puts it in the box · Esc closes</p>

<style>
  .search {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 36px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    background: var(--bg);
    border: 1px solid var(--line-strong);
    color: var(--text-3);
  }
  .search:focus-within {
    border-color: var(--cyan);
    box-shadow: 0 0 0 1px var(--cyan);
  }
  .search input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: transparent;
    color: var(--text);
    font: 400 13px/1 var(--font);
    padding: 0;
  }
  .found {
    font: 400 12px/1 var(--font);
    color: var(--text-3);
    white-space: nowrap;
  }
  .list {
    margin-top: 6px;
    max-height: 320px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .row {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 6px 10px;
    border-radius: 7px;
    cursor: pointer;
  }
  .row.on {
    background: var(--selection);
  }
  .top {
    display: flex;
    gap: 8px;
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
  .when {
    margin-left: auto;
    white-space: nowrap;
  }
  .text {
    font: 400 13px/18px var(--font);
    color: var(--text);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .none {
    padding: 8px 10px;
    color: var(--text-2);
  }
  .foot {
    padding: 8px 10px 2px;
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
</style>
