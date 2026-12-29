<script lang="ts">
  // The model flyout (design spec 6c): over the Options popover's right
  // column, the models by server for one role (main conversation,
  // subagents, vision), a search, the loaded dot and "Current". A model the
  // console has not loaded asks inline first ("Load Nova on the console?");
  // nothing loads without that yes. The engine's own setter does the rest
  // (set_control; its load question is answered with this yes).
  import { onMount, tick } from "svelte";
  import type { Control, ControlOption } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";
  import Icon from "../../../lib/ui/Icon.svelte";
  import { answerPicker } from "../actions.svelte";
  import { popoverAsking } from "../../prompts";

  type Role = "model" | "submodel" | "vision";
  let { session, role = $bindable(), onclose }: { session: Session; role?: Role; onclose: () => void } = $props();

  const roles: { id: Role; label: string }[] = [
    { id: "model", label: "Main conversation" },
    { id: "submodel", label: "Subagents" },
    { id: "vision", label: "Vision" },
  ];

  const st = $derived(session.t.state);
  const controls = $derived(st.controls ?? []);
  const control = (name: string): Control | undefined => controls.find((c) => c.name === name);
  const main = $derived(control("model"));
  const ctl = $derived(control(role ?? "model"));
  const provider = $derived(st.status?.provider ?? "");

  let q = $state("");
  let search = $state<HTMLInputElement>();
  let confirm = $state<string | undefined>();
  let problem = $state<{ value: string; text: string } | undefined>();
  let busy = $state(false);

  onMount(() => {
    search?.focus();
  });

  $effect(() => {
    void role;
    confirm = undefined;
    problem = undefined;
  });

  // The role's own options; a role the session does not list yet offers the
  // main model's list (vision: those that see pictures).
  const options = $derived.by((): ControlOption[] => {
    let list = ctl?.options ?? [];
    if (!list.length && role !== "model") {
      list = (main?.options ?? []).filter((o) => role !== "vision" || /vision|pictures|images/i.test((o.meta ?? "") + " " + (o.description ?? "")));
    }
    const s = q.trim().toLowerCase();
    return list.filter((o) => o.value !== "same" && o.value !== "auto" && (!s || (o.label + " " + (o.description ?? "") + " " + (o.group ?? "")).toLowerCase().includes(s)));
  });
  const groups = $derived.by(() => {
    const out: { name: string; rows: ControlOption[] }[] = [];
    for (const o of options) {
      const name = o.group || provider || "Models";
      let g = out.find((x) => x.name === name);
      if (!g) out.push((g = { name, rows: [] }));
      g.rows.push(o);
    }
    return out;
  });
  const current = $derived(String(ctl?.value ?? (role === "submodel" ? "same" : role === "vision" ? "auto" : "")));
  const loaded = $derived((main?.options ?? []).find((o) => o.loaded));
  const knowsLoading = $derived((main?.options ?? []).some((o) => o.loaded !== undefined));

  function cols(o: ControlOption): string {
    const parts = (o.meta ?? "").split(" · ").filter(Boolean);
    return role === "vision" ? parts.filter((p) => !/subagent/i.test(p)).join(" · ") : parts.join(" · ");
  }

  async function pick(o: ControlOption | { value: string; label: string; loaded?: boolean }) {
    problem = undefined;
    if (o.value === current) return;
    if (role === "model" && o.loaded === false && confirm !== o.value) {
      confirm = o.value;
      await tick();
      document.getElementById(`kdc-confirm-${o.value}`)?.focus();
      return;
    }
    busy = true;
    try {
      const ack = await popoverAsking(session.id, async () => {
        const ack = await session.send({ type: "set_control", name: role ?? "model", value: o.value });
        if (ack.status === "prompt") await answerPicker(session, ack.prompt_id, /^(yes|load)/i);
        return ack;
      });
      if (ack.status === "refused") {
        problem = { value: o.value, text: ack.message || "That model cannot be chosen now." };
        return;
      }
      confirm = undefined;
      onclose();
    } finally {
      busy = false;
    }
  }

  function key(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      if (confirm) confirm = undefined;
      else onclose();
    }
  }
</script>

<div class="fly kd-pop" role="dialog" aria-label="Choose a model" tabindex="-1" onkeydown={key}>
  <div class="tabs" role="tablist" aria-label="What is this model for?">
    {#each roles as r (r.id)}
      <button type="button" role="tab" aria-selected={role === r.id} class={{ on: role === r.id }} onclick={() => (role = r.id)}>{r.label}</button>
    {/each}
    <button type="button" class="back" aria-label="Back to Options" onclick={onclose}><Icon name="close" size={14} /></button>
  </div>
  <div class="find">
    <label>
      <Icon name="search" size={14} />
      <span class="sr-only">Search models</span>
      <input bind:this={search} bind:value={q} placeholder="Search models" spellcheck="false" />
    </label>
  </div>
  <div class="list kd-thin-scroll">
    {#if role === "submodel"}
      <button type="button" class={["row one", { cur: current === "same" }]} onclick={() => pick({ value: "same", label: "Same as main" })}>
        <span class="slot" aria-hidden="true"></span><span class="name">Same as main</span>{#if current === "same"}<span class="tag">Current</span>{/if}
        <span class="cols">{st.status?.model_name ?? ""}</span>
      </button>
    {:else if role === "vision"}
      <button type="button" class={["row", { cur: current === "auto" || current === "" }]} onclick={() => pick({ value: "auto", label: "Automatic" })}>
        <span class="top"><span class="slot" aria-hidden="true"></span><span class="name">Automatic</span>{#if current === "auto" || current === ""}<span class="tag">Current</span>{/if}</span>
        <span class="desc">A model on your servers that reads images</span>
      </button>
    {/if}
    {#each groups as g (g.name)}
      <div class="head"><span>{g.name}</span></div>
      {#each g.rows as o (o.value)}
        {#if confirm === o.value}
          <div class="confirm kd-unfold">
            <div class="top"><span class="name">{o.label}</span><span class="cols">{cols(o)}</span></div>
            <p>Load {o.label} on the console? It takes about a minute{loaded ? `, and ${loaded.label} stops` : ""}.</p>
            <div class="btns">
              <button type="button" id="kdc-confirm-{o.value}" class="primary" disabled={busy} onclick={() => pick(o)}>Yes, load {o.label}</button>
              <button type="button" class="secondary" onclick={() => (confirm = undefined)}>No</button>
            </div>
          </div>
        {:else}
          <button type="button" class={["row", { cur: o.value === current }]} disabled={o.disabled} onclick={() => pick(o)}>
            <span class="top">
              <span class={["slot", { loaded: o.loaded }]} aria-hidden="true"></span>
              <span class="name">{o.label}</span>
              {#if o.loaded}<span class="sr-only">loaded</span>{/if}
              {#if o.value === current}<span class="tag">Current</span>{/if}
              <span class="cols">{cols(o)}</span>
            </span>
            {#if o.description}<span class="desc">{o.description}</span>{/if}
          </button>
          {#if problem?.value === o.value}<p class="problem" role="alert">{problem.text}</p>{/if}
        {/if}
      {/each}
    {/each}
    {#if !groups.length}
      <p class="none">{q ? `No model matches “${q}”.` : "No models are offered for this yet."}</p>
    {/if}
  </div>
  {#if knowsLoading}
    <div class="foot">
      <!-- only the loaded model's own server loads and unloads: another server's model (Kyro Cloud's Sparky) leaves it loaded -->
      {#if loaded}<span class="slot loaded" aria-hidden="true"></span><span>loaded · picking another {[loaded.group || provider, "model"].filter(Boolean).join(" ")} unloads {loaded.label}</span>
      {:else}<span>Nothing is loaded · picking a model loads it</span>{/if}
    </div>
  {/if}
</div>

<style>
  .fly {
    position: absolute;
    left: 50%;
    top: -1px;
    bottom: -1px;
    z-index: 2;
    width: min(420px, calc(50% + 39px));
    background: var(--surface-2);
    border: 1px solid var(--line);
    border-radius: var(--r-pop);
    box-shadow: var(--shadow-pop);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  @media (max-width: 760px) {
    .fly {
      left: -1px;
      right: -1px;
      width: auto;
    }
  }
  .tabs {
    flex: none;
    display: flex;
    gap: 2px;
    padding: 4px 6px 0 10px;
    border-bottom: 1px solid var(--line-soft);
  }
  .tabs button {
    height: 36px;
    padding: 0 10px;
    border: 0;
    background: transparent;
    color: var(--text-2);
    font: 500 13px/1 var(--font);
    white-space: nowrap;
    box-shadow: inset 0 -2px 0 transparent;
  }
  .tabs button.on {
    color: var(--text);
    box-shadow: inset 0 -2px 0 var(--cyan);
  }
  .tabs .back {
    margin-left: auto;
    width: 32px;
    padding: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border-radius: var(--r-btn);
  }
  .find {
    flex: none;
    padding: 10px 12px 6px;
  }
  .find label {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    padding: 0 10px;
    border-radius: var(--r-btn);
    background: var(--bg);
    border: 1px solid var(--line-strong);
    color: var(--text-3);
  }
  .find input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: transparent;
    color: var(--text);
    font: 400 13px/1 var(--font);
    padding: 0;
  }
  .find label:focus-within {
    border-color: var(--cyan);
    box-shadow: 0 0 0 1px var(--cyan);
  }
  .list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 0 6px 6px;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .head {
    display: flex;
    align-items: baseline;
    gap: 6px;
    padding: 10px 10px 4px;
    font: 600 11px/16px var(--font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--text-3);
  }
  .row {
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 2px;
    min-height: 48px;
    padding: 6px 10px;
    border: 0;
    border-radius: var(--r-btn);
    background: transparent;
    text-align: left;
    width: 100%;
    color: var(--text);
  }
  .row.one {
    flex-direction: row;
    align-items: center;
    gap: 8px;
    min-height: 40px;
  }
  .row:hover {
    background: var(--surface-3);
  }
  .row.cur {
    background: var(--selection);
  }
  .row:disabled {
    opacity: 0.45;
  }
  .top {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-width: 0;
  }
  .slot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex: none;
  }
  .slot.loaded {
    background: var(--ok);
  }
  .name {
    font: 600 13px/18px var(--font);
    color: var(--text);
    white-space: nowrap;
  }
  .tag {
    font: 500 11px/16px var(--font);
    color: var(--text-3);
  }
  .cols {
    margin-left: auto;
    font: 400 12px/16px var(--font);
    color: var(--text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
    font-variant-numeric: tabular-nums;
  }
  .desc {
    padding-left: 15px;
    max-width: 100%;
    font: 400 12px/16px var(--font);
    color: var(--text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .confirm {
    background: var(--warn-bg);
    border-radius: var(--r-btn);
    padding: 10px 12px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .confirm .cols {
    color: var(--text-2);
  }
  .confirm p {
    font: 400 13px/19px var(--font);
    color: var(--text);
  }
  .btns {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .primary,
  .secondary {
    height: 28px;
    padding: 0 12px;
    border-radius: var(--r-btn);
    font: 500 12.5px/1 var(--font);
    white-space: nowrap;
  }
  .primary {
    border: 0;
    background: var(--cyan);
    color: var(--on-cyan);
    font-weight: 600;
  }
  .secondary {
    border: 1px solid var(--line);
    background: var(--surface-3);
    color: var(--text);
  }
  .problem {
    padding: 2px 10px 6px 25px;
    font: 400 12.5px/18px var(--font);
    color: var(--warn-text);
  }
  .none {
    padding: 10px;
    color: var(--text-2);
  }
  .foot {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 10px 14px;
    border-top: 1px solid var(--line-soft);
    font: 400 12px/16px var(--font);
    color: var(--text-3);
  }
</style>
