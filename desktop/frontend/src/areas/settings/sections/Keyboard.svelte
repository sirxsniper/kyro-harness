<script lang="ts">
  // Keyboard (SettingsAppearance board): every shortcut of the window, each
  // changed by pressing the new keys (Esc keeps the old ones), a clash named
  // ("Also used by: …"), and Reset. Saved in the window's prefs.
  import { DefaultKeys } from "../../../lib/contract";
  import { settings } from "../ctx.svelte";
  import Icon from "../ui/Icon.svelte";
  import { clashes, comboOf, keyGroups, keysOf, showKeys } from "./keys";
  import { MAC_SYSTEM, onMac } from "../../../lib/ui/keyname";

  const { prefs } = settings();
  let recording = $state("");
  let pending = $state<{ keys: string; clash: string[] } | undefined>();

  const changed = $derived(Object.entries(prefs.p.keys ?? {}).filter(([id, k]) => k && k !== DefaultKeys[id]).length);
  const total = $derived(keyGroups.reduce((n, g) => n + g.actions.length, 0));

  function start(id: string) {
    recording = id;
    pending = undefined;
  }

  function save(id: string, keys: string) {
    void prefs.set({ keys: { [id]: keys === DefaultKeys[id] ? "" : keys } }, "key-" + id);
    recording = "";
    pending = undefined;
  }

  function press(e: KeyboardEvent) {
    if (!recording) return;
    e.preventDefault();
    e.stopPropagation();
    if (e.key === "Escape" && !e.ctrlKey && !e.altKey && !e.shiftKey) {
      recording = "";
      pending = undefined;
      return;
    }
    const combo = comboOf(e);
    if (!combo) return;
    if (combo === "Enter" || combo === "Ctrl+C") {
      pending = { keys: combo, clash: [combo === "Enter" ? "Send" : "Copy"] };
      return;
    }
    // macOS keeps Cmd H, Cmd Option H and Cmd M (lib/ui/keyname.ts): never one of the window's
    if (onMac() && MAC_SYSTEM.has(combo)) {
      pending = { keys: combo, clash: ["macOS (" + (combo === "Ctrl+M" ? "Minimize" : combo === "Ctrl+H" ? "Hide Kyro Desktop" : "Hide Others") + ")"] };
      return;
    }
    const clash = clashes(recording, combo, prefs.p.keys ?? {});
    if (clash.length) pending = { keys: combo, clash };
    else save(recording, combo);
  }
</script>

<svelte:window onkeydowncapture={press} />

<div class="group">
  <div class="caption-row">
    <h3 class="caption">Keyboard shortcuts</h3>
    <span class="meta">{total} shortcuts · {changed} changed</span>
  </div>
  <div class="card">
    <div class="table plain" role="table" aria-label="Keyboard shortcuts">
      <div role="row" class="tr th">
        <span role="columnheader">Action</span><span role="columnheader">Keys</span><span role="columnheader" class="r">Change · Reset</span>
      </div>
      {#each keyGroups as g (g.name)}
        <div role="row" class="tr grp"><span role="cell">{g.name}</span></div>
        {#each g.actions as a (a.id)}
          {const keys = $derived(keysOf(a.id, prefs.p.keys ?? {}))}
          {const isChanged = $derived(!!prefs.p.keys?.[a.id] && prefs.p.keys[a.id] !== DefaultKeys[a.id])}
          <div role="row" class={["tr", { rec: recording === a.id }]}>
            <span role="cell" class="act">{a.label}</span>
            <span role="cell" class="keys">
              {#if recording === a.id}
                <span class="listen" aria-live="polite"><kbd>{pending ? showKeys(pending.keys) : "…"}</kbd>press the new keys</span>
              {:else}
                <kbd>{showKeys(keys)}</kbd>
              {/if}
              {#if a.also}<span class="also">also</span>{#each a.also as k (k)}<kbd>{showKeys(k)}</kbd>{/each}{/if}
              {#if isChanged && recording !== a.id}<span class="was">was {showKeys(DefaultKeys[a.id])}</span>{/if}
              {#if prefs.said["key-" + a.id]}<span class={["saved", prefs.said["key-" + a.id].level]} role="status">{prefs.said["key-" + a.id].text}</span>{/if}
            </span>
            <span role="cell" class="r">
              {#if a.fixed}
                <span class="fixed">fixed</span>
              {:else if recording === a.id}
                <button type="button" class="btn small" onclick={() => ((recording = ""), (pending = undefined))}>Cancel</button>
              {:else}
                <button type="button" class="btn ghost small" aria-label="Change the keys for {a.label}" onclick={() => start(a.id)}>Change</button>
                <button
                  type="button"
                  class="btn ghost small"
                  aria-label="Reset {a.label}"
                  aria-disabled={isChanged ? undefined : "true"}
                  onclick={() => isChanged && save(a.id, DefaultKeys[a.id])}>Reset</button>
              {/if}
            </span>
            {#if recording === a.id && pending}
              <span role="cell" class="clash kd-unfold">
                <Icon name="warn" size={14} />
                <span>
                  Also used by: {pending.clash.join(", ")}.
                  <span class="dim">Press other keys, or Esc to keep {showKeys(keys)}.</span>
                </span>
                {#if !["Enter", "Ctrl+C"].includes(pending.keys) && !(onMac() && MAC_SYSTEM.has(pending.keys))}
                  <button type="button" class="btn small" onclick={() => save(a.id, pending!.keys)}>Use them anyway</button>
                {/if}
              </span>
            {/if}
          </div>
        {/each}
      {/each}
    </div>
    <p class="intro">Enter and Ctrl C cannot be changed. Page Up, Page Down, Ctrl Home and Ctrl End scroll the conversation. Saved with the window's settings in the data folder.</p>
  </div>
</div>

<style>
  .table {
    display: flex;
    flex-direction: column;
  }
  .tr {
    display: grid;
    /* a fixed last column: a row recording keys (Cancel) keeps the keys where the others have them */
    grid-template-columns: minmax(0, 1.3fr) minmax(0, 1.5fr) 128px;
    gap: 4px 12px;
    align-items: center;
    min-height: 40px;
    padding: 4px 16px;
    border-bottom: 1px solid var(--k-line-soft);
    font: 400 13px/18px var(--k-font);
  }
  .th {
    min-height: 34px;
    font: 600 11px/16px var(--k-font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--k-text3);
  }
  .grp {
    min-height: 32px;
    background: var(--k-s1);
    font: 600 12px/16px var(--k-font);
    color: var(--k-text2);
  }
  .grp span {
    grid-column: 1 / -1;
  }
  .rec {
    background: var(--k-sel);
  }
  .keys {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .also,
  .was,
  .fixed {
    font-size: 12px;
    color: var(--k-text3);
  }
  .listen {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: 12.5px;
    color: var(--k-cyan-text);
  }
  .r {
    display: flex;
    justify-content: flex-end;
    gap: 2px;
  }
  .clash {
    grid-column: 1 / -1;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    padding: 2px 0 6px;
    font-size: 12.5px;
    color: var(--k-warn-text);
  }
  .dim {
    color: var(--k-text3);
  }
</style>
