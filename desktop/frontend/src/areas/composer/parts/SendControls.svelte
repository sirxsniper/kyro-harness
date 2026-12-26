<script lang="ts">
  // Send, Stop and the split Send (design spec 6a, 6g): idle, the round
  // Send (greyed while there is nothing to send); while Kyro works, Stop,
  // and once you type, Send splits: at its next step (Enter), after this
  // turn (Tab), or as a side question (/btw). Goal mode says "Set goal".
  import Icon from "../../../lib/ui/Icon.svelte";
  import Kbd from "../../../lib/ui/Kbd.svelte";
  import type { BoxMode } from "../draft.svelte";

  let {
    uid,
    empty,
    working,
    mode,
    stopping,
    afterTurn,
    onsend,
    onstop,
  }: {
    uid: string;
    empty: boolean;
    working: boolean;
    mode: BoxMode;
    stopping: boolean;
    /** The session can keep a message for after the turn. */
    afterTurn: boolean;
    onsend: (how: "now" | "after" | "side") => void;
    onstop: () => void;
  } = $props();

  let menu = $state<HTMLElement>();
  let open = $state(false);

  function pick(how: "now" | "after" | "side") {
    menu?.hidePopover();
    onsend(how);
  }

  const sendLabel = $derived(mode === "shell" ? "Run the command" : mode === "side" ? "Ask the side question" : mode === "goal" ? "Set goal" : "Send");
</script>

{#if working && mode !== "side"}
  <button type="button" class="stop" aria-label="Stop" title="Stop (Esc)" aria-disabled={stopping ? "true" : undefined} onclick={onstop}><Icon name="stop" size={18} /></button>
{/if}

{#if mode === "goal"}
  <button type="button" class="text" aria-disabled={empty ? "true" : undefined} onclick={() => !empty && onsend("now")}>Set goal</button>
{:else if working && !empty && mode === "message"}
  <span class="split" style="anchor-name: --kdc-send-{uid}">
    <button type="button" class="text main" title="Send: Kyro reads it at its next step (Enter)" onclick={() => onsend("now")}>Send</button>
    <button type="button" class="more" popovertarget="kdc-sendmenu-{uid}" aria-haspopup="menu" aria-expanded={open} aria-label="More ways to send"><Icon name="chevron-down" size={14} /></button>
  </span>
  <div
    bind:this={menu}
    id="kdc-sendmenu-{uid}"
    popover="auto"
    role="menu"
    aria-label="Send"
    class="menu kd-popover"
    style="position-anchor: --kdc-send-{uid}"
    ontoggle={(e) => (open = (e as ToggleEvent).newState === "open")}>
    <button type="button" role="menuitem" onclick={() => pick("now")}><span>At its next step</span><Kbd keys="Enter" /></button>
    {#if afterTurn}<button type="button" role="menuitem" onclick={() => pick("after")}><span>After this turn</span><Kbd keys="Tab" /></button>{/if}
    <button type="button" role="menuitem" onclick={() => pick("side")}><span>As a side question</span><span class="hint">/btw</span></button>
  </div>
{:else if !working || mode === "side"}
  <button type="button" class="send" aria-label={sendLabel} title="{sendLabel} (Enter)" aria-disabled={empty ? "true" : undefined} onclick={() => !empty && onsend(mode === "side" ? "side" : "now")}
    ><Icon name="send" size={18} /></button>
{/if}

<style>
  .send,
  .stop {
    width: 36px;
    height: 36px;
    border-radius: 10px;
    border: 0;
    padding: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
  }
  .send {
    background: var(--cyan);
    color: var(--on-cyan);
  }
  .send:hover {
    background: var(--cyan-hover);
  }
  .send[aria-disabled="true"] {
    background: var(--surface-3);
    color: var(--text-off);
  }
  .stop {
    border: 1px solid var(--bad-line);
    background: var(--full-bg);
    color: var(--bad);
  }
  .text {
    height: 36px;
    padding: 0 14px;
    border-radius: 10px;
    border: 0;
    background: var(--cyan);
    color: var(--on-cyan);
    font: 600 13px/1 var(--font);
    white-space: nowrap;
    flex: none;
  }
  .text[aria-disabled="true"] {
    background: var(--surface-3);
    color: var(--text-off);
  }
  .split {
    display: inline-flex;
    flex: none;
  }
  .split .main {
    border-radius: 10px 0 0 10px;
    padding: 0 12px;
  }
  .more {
    width: 28px;
    height: 36px;
    border-radius: 0 10px 10px 0;
    border: 0;
    padding: 0;
    background: var(--cyan);
    color: var(--on-cyan);
    box-shadow: inset 1px 0 0 rgba(4, 38, 42, 0.25);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .text:hover,
  .more:hover,
  .more[aria-expanded="true"] {
    background: var(--cyan-hover);
  }
  .menu {
    position: fixed;
    inset: auto;
    margin: 0;
    right: anchor(right);
    bottom: calc(anchor(top) + 8px);
    width: 236px;
    background: var(--surface-2);
    border: 1px solid var(--line);
    border-radius: var(--r-pop);
    box-shadow: var(--shadow-pop);
    padding: 6px;
    color: var(--text);
  }
  .menu:popover-open {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .menu button {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 32px;
    padding: 0 10px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--text);
    font: 400 13px/1 var(--font);
    text-align: left;
    width: 100%;
  }
  .menu button span:first-child {
    flex: 1;
  }
  .menu button:hover,
  .menu button:focus-visible {
    background: var(--surface-3);
  }
  .hint {
    font-size: 12px;
    color: var(--text-3);
  }
</style>
