<script lang="ts">
  // The engine's prompts a settings change opens, as dialogs (spec 4 Modal
  // and 8h): its pickers (a server's actions, a model list, a confirm), its
  // fields (a key, an address), a question, a permission, and the Kyro
  // console's device-code sign-in and an MCP server's sign-in (Dialogs
  // board). Answers go back through the EngineLink, which follows the flow
  // to its end.
  import { untrack } from "svelte";
  import type { Backend, PromptOption } from "../../../lib/contract";
  import type { EngineLink } from "../engine.svelte";
  import Modal from "../ui/Modal.svelte";
  import Icon from "../ui/Icon.svelte";
  import SignIn from "./SignIn.svelte";
  import McpSignIn from "./McpSignIn.svelte";
  import { splitTitle } from "./text";

  let { engine, backend }: { engine: EngineLink; backend: Backend } = $props();

  type Fields = {
    title?: string;
    label?: string;
    text?: string;
    header?: string;
    hint?: string;
    note?: string;
    mask?: boolean;
    value?: string;
    text_max?: number;
    options?: PromptOption[];
    selected?: string;
    filter?: boolean;
    required?: boolean;
    actions?: { id: string; label: string }[];
    allow_text?: boolean;
    text_label?: string;
    placeholder?: string;
    summary?: string;
    reason?: string;
    tool?: string;
  };

  const p = $derived(engine.dialog);
  const f = $derived((p?.fields ?? {}) as Fields);
  const head = $derived(splitTitle(f.title ?? f.label ?? f.header ?? ""));
  const signIn = $derived(p?.kind === "picker" && /^Sign in to your Kyro console/.test(f.title ?? ""));
  const mcpSignIn = $derived(p?.kind === "picker" && /^Sign in to the MCP server/.test(f.title ?? ""));

  let filter = $state("");
  let text = $state("");
  let sel = $state("");
  let list = $state<HTMLDivElement>();

  // A new prompt starts clean (only a new one: its fields may change while it is open).
  let shownId = "";
  $effect.pre(() => {
    const id = p?.id ?? "";
    if (id === shownId) return;
    shownId = id;
    untrack(() => {
      filter = "";
      text = (p?.kind === "field" && !f.mask && f.value) || "";
      sel = f.selected ?? f.options?.find((o) => o.current)?.id ?? f.options?.[0]?.id ?? "";
    });
  });

  const shown = $derived.by(() => {
    const q = filter.trim().toLowerCase();
    const all = f.options ?? [];
    return q ? all.filter((o) => (o.label + " " + (o.description ?? "") + " " + (o.group ?? "")).toLowerCase().includes(q)) : all;
  });

  const answer = (a: { option_id?: string; action?: string; text?: string; dismiss?: boolean }) => void engine.answer(a);
  const dismiss = () => {
    if (!f.required) answer({ dismiss: true });
  };

  function pick(o: PromptOption) {
    if (o.disabled) return;
    answer({ option_id: o.id });
  }

  function listKey(e: KeyboardEvent) {
    if (!list) return;
    const all = [...list.querySelectorAll<HTMLButtonElement>("button.opt:not([aria-disabled='true'])")];
    const i = all.indexOf(document.activeElement as HTMLButtonElement);
    let n = -1;
    if (e.key === "ArrowDown") n = Math.min(all.length - 1, i + 1);
    else if (e.key === "ArrowUp") n = Math.max(0, i - 1);
    else if (e.key === "Home") n = 0;
    else if (e.key === "End") n = all.length - 1;
    if (n < 0) return;
    e.preventDefault();
    all[n]?.focus();
  }

  function filterKey(e: KeyboardEvent) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      list?.querySelector<HTMLButtonElement>("button.opt")?.focus();
    } else if (e.key === "Enter" && shown.length === 1) {
      e.preventDefault();
      pick(shown[0]);
    }
  }

  function grouped(opts: PromptOption[]): { group: string; opts: PromptOption[] }[] {
    const out: { group: string; opts: PromptOption[] }[] = [];
    for (const o of opts) {
      const g = o.group ?? "";
      const last = out.at(-1);
      if (last && last.group === g) last.opts.push(o);
      else out.push({ group: g, opts: [o] });
    }
    return out;
  }
</script>

{#if p}
  {#key p.id}
    {#if signIn}
      <SignIn title={f.title ?? ""} options={f.options ?? []} {backend} onpick={pick} ondismiss={dismiss} />
    {:else if mcpSignIn}
      <McpSignIn title={f.title ?? ""} options={f.options ?? []} {backend} onpick={pick} ondismiss={dismiss} />
    {:else if p.kind === "picker"}
      <Modal title={head.title} required={f.required} onclose={dismiss} wide={(f.options?.length ?? 0) > 8}>
        {#if head.body}<p class="dlg-body">{head.body}</p>{/if}
        {#if f.filter || (f.options?.length ?? 0) > 10}
          <label class="flt">
            <Icon name="search" />
            <span class="sr">Filter</span>
            <!-- svelte-ignore a11y_autofocus (the dialog's first control) -->
            <input type="search" placeholder="Type to filter" bind:value={filter} onkeydown={filterKey} autofocus />
          </label>
        {/if}
        <!-- svelte-ignore a11y_no_noninteractive_element_interactions (arrow keys move between its buttons) -->
        <div class="opts" role="group" aria-label={head.title} bind:this={list} onkeydown={listKey}>
          {#each grouped(shown) as g (g.group + g.opts[0]?.id)}
            {#if g.group}<div class="grp">{g.group}</div>{/if}
            {#each g.opts as o (o.id)}
              <button
                type="button"
                class={["opt", { sel: o.id === sel }]}
                aria-disabled={o.disabled ? "true" : undefined}
                aria-current={o.current ? "true" : undefined}
                onfocus={() => (sel = o.id)}
                onmouseenter={() => (sel = o.id)}
                onclick={() => pick(o)}>
                <span class="opt-text">
                  <span class="opt-label">{o.label}</span>
                  {#if o.description}<span class="opt-desc">{o.description}</span>{/if}
                </span>
                {#if o.current}<span class="cur">Current</span>{/if}
                {#if o.recommended}<span class="chip ok">Recommended</span>{/if}
                <Icon name="chevron-right" size={14} />
              </button>
            {/each}
          {:else}
            <p class="none">Nothing matches.</p>
          {/each}
        </div>
        {#if f.note}<p class="note"><Icon name="info" size={14} />{f.note}</p>{/if}
        {#snippet buttons()}
          {#each f.actions ?? [] as a (a.id)}
            <button type="button" class="btn" disabled={!sel} onclick={() => answer({ option_id: sel, action: a.id })}>{a.label}</button>
          {/each}
          {#if !f.required}<button type="button" class="btn" onclick={dismiss}>Cancel</button>{/if}
        {/snippet}
      </Modal>
    {:else if p.kind === "field"}
      <Modal title={head.title || "Kyro asks"} onclose={dismiss}>
        <form
          class="fld"
          onsubmit={(e) => {
            e.preventDefault();
            answer({ text });
          }}>
          {#if head.body}<p class="dlg-body">{head.body}</p>{/if}
          <label class="field-label">
            <span class="sr">{head.title}</span>
            <!-- svelte-ignore a11y_autofocus (the dialog's only field) -->
            <input
              class={["input", { mono: f.mask }]}
              type={f.mask ? "password" : "text"}
              autocomplete="off"
              spellcheck="false"
              maxlength={f.text_max || undefined}
              bind:value={text}
              autofocus />
          </label>
          {#if f.hint}<p class="hint">{f.hint}</p>{/if}
          <div class="dlg-buttons">
            <button type="button" class="btn" onclick={dismiss}>Cancel</button>
            <button type="submit" class="btn primary">{f.mask ? "Save the key" : "Save"}</button>
          </div>
        </form>
      </Modal>
    {:else if p.kind === "question"}
      <Modal title={f.header ? f.header : "Kyro asks"} onclose={dismiss}>
        <p class="dlg-body">{f.text}</p>
        <div class="opts" role="group" aria-label={f.text ?? "Choices"}>
          {#each f.options ?? [] as o (o.id)}
            <button type="button" class="opt" onclick={() => pick(o)}>
              <span class="opt-text"><span class="opt-label">{o.label}</span>{#if o.description}<span class="opt-desc">{o.description}</span>{/if}</span>
              {#if o.recommended}<span class="chip ok">Recommended</span>{/if}
            </button>
          {/each}
        </div>
        {#if f.allow_text}
          <form
            class="fld"
            onsubmit={(e) => {
              e.preventDefault();
              if (text.trim()) answer({ text });
            }}>
            <label class="field-label">{f.text_label || "Something else"}
              <textarea class="input area" rows="2" placeholder={f.placeholder} maxlength={f.text_max || undefined} bind:value={text}></textarea>
            </label>
            <div class="dlg-buttons">
              <button type="button" class="btn" onclick={dismiss}>Not now</button>
              <button type="submit" class="btn primary" disabled={!text.trim()}>Send</button>
            </div>
          </form>
        {/if}
      </Modal>
    {:else}
      <Modal title={f.title ?? "Allow it?"} onclose={dismiss}>
        {#if f.summary}<code class="sum">{f.summary}</code>{/if}
        {#if f.reason}<p class="dlg-body">{f.reason}</p>{/if}
        {#snippet buttons()}
          {#each f.options ?? [] as o (o.id)}
            <button type="button" class={["btn", { primary: o.style === "primary", danger: o.style === "danger" }]} onclick={() => answer({ option_id: o.id })}>{o.label}</button>
          {/each}
        {/snippet}
      </Modal>
    {/if}
  {/key}
{/if}

<style>
  .opts {
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: min(52vh, 460px);
    overflow: auto;
    margin: 0 -8px;
    padding: 0 8px;
  }
  .grp {
    font: 600 11px/16px var(--k-font);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--k-text3);
    padding: 10px 10px 4px;
  }
  .opt {
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 40px;
    padding: 6px 10px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--k-text);
    text-align: left;
    width: 100%;
  }
  .opt.sel,
  .opt:hover {
    background: var(--k-s3);
  }
  .opt:focus-visible {
    outline-offset: -2px;
  }
  .opt[aria-disabled="true"] {
    opacity: 0.5;
    cursor: default;
  }
  .opt :global(svg) {
    color: var(--k-text3);
  }
  .opt-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .opt-label {
    font: 500 13.5px/18px var(--k-font);
    overflow-wrap: anywhere;
  }
  .opt-desc {
    font: 400 12px/16px var(--k-font);
    color: var(--k-text3);
    overflow-wrap: anywhere;
  }
  .cur {
    font: 500 12px/16px var(--k-font);
    color: var(--k-text3);
  }
  .flt {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 34px;
    padding: 0 10px;
    border-radius: 8px;
    border: 1px solid var(--k-line-strong);
    background: var(--k-bg);
    color: var(--k-text3);
  }
  .flt input {
    flex: 1;
    min-width: 0;
    border: 0;
    background: transparent;
    color: var(--k-text);
    outline: none;
    font-size: 13px;
  }
  .note,
  .hint {
    display: flex;
    gap: 6px;
    align-items: flex-start;
    margin: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .none {
    margin: 8px 10px;
    color: var(--k-text3);
    font-size: 13px;
  }
  .fld {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .area {
    height: auto;
    padding: 8px 10px;
    resize: vertical;
    line-height: 20px;
  }
  .sum {
    align-self: flex-start;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
