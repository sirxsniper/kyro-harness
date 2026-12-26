<script lang="ts">
  // The Rewind and Fork dialogs (design spec 8e; Sessions board): drawn by
  // the panel, answered through the engine's own /rewind and /fork pickers,
  // so what each choice does is exactly the terminal's. Rewind has two
  // steps (which message, then what goes back); a message named by the row
  // the user pressed is chosen at once.
  import "../panel.css";
  import Icon from "../Icon.svelte";
  import { runCommand, send } from "../lib/commands";
  import { firstLine } from "../lib/format";
  import { claimPrompt } from "../../prompts";
  import type { Toasts } from "../lib/host.svelte";
  import type { Item, PickerFields } from "../../../lib/contract";
  import type { Session } from "../../../lib/session/store.svelte";

  let {
    session,
    kind,
    message,
    toasts,
    onclose,
  }: { session: Session; kind: "rewind" | "fork"; /** The message the user pressed "Rewind to before" or "Fork from here" on. */ message?: string; toasts: Toasts; onclose: (done: boolean) => void } = $props();

  let dlg = $state<HTMLDialogElement>();
  let promptId = $state<string | undefined>();
  let picked = $state<string | undefined>();
  let step = $state(1);
  let chosenText = $state("");
  let busy = $state(true);
  let autoPicked = false;
  // The prompt host leaves the pickers this dialog answers alone.
  const released: (() => void)[] = [];
  function claim(id: string) {
    released.push(claimPrompt(id));
  }
  function releaseAll() {
    while (released.length) released.pop()?.();
  }

  const picker = $derived(promptId ? (session.t.items.find((i) => i.id === promptId) as Item<"picker"> | undefined) : undefined);
  const fields = $derived(picker?.fields as PickerFields | undefined);
  const options = $derived(fields?.options ?? []);

  // Rewind step 2 is a second picker: the session's next open one.
  $effect(() => {
    if (!fields?.resolved || kind !== "rewind" || step !== 1) return;
    const next = session.prompt;
    if (next && next.kind === "picker" && next.id !== promptId) {
      claim(next.id);
      promptId = next.id;
      step = 2;
      picked = (next.fields as PickerFields).options.find((o) => /keeping a note/i.test(o.label))?.id ?? (next.fields as PickerFields).options[0]?.id;
      busy = false;
    }
  });

  function norm(s: string): string {
    return firstLine(s, 400).replace(/^Before /, "").replace(/…$/, "").trim().toLowerCase();
  }

  function matching(): string | undefined {
    if (!message) return undefined;
    const want = norm(message);
    return options.find((o) => {
      const have = norm(o.label);
      return have && (want.startsWith(have) || have.startsWith(want));
    })?.id;
  }

  async function start() {
    busy = true;
    step = 1;
    const ack = await runCommand(session, kind, undefined, toasts);
    if (!ack || ack.status !== "prompt" || !ack.prompt_id) {
      const said = ack?.lines?.map((l) => l.text).join(" ") || ack?.message;
      if (said) toasts.show({ title: said, level: "info" });
      onclose(false);
      return;
    }
    claim(ack.prompt_id);
    promptId = ack.prompt_id;
    busy = false;
  }

  // When the first picker comes, choose the row's message; for a rewind, answer it at once.
  $effect(() => {
    if (step !== 1 || !options.length || picked) return;
    picked = matching() ?? options[0]?.id;
    if (kind === "rewind" && message && matching() && !autoPicked) {
      autoPicked = true;
      void answer();
    }
  });

  async function answer() {
    if (!promptId || !picked) return;
    const at = step;
    busy = true;
    chosenText = options.find((o) => o.id === picked)?.label ?? "";
    const ack = await send(session, { type: "answer", request_id: promptId, option_id: picked }, toasts);
    if (!ack) {
      busy = false;
      return;
    }
    if (kind === "fork" || at === 2) {
      done(true);
      return;
    }
    // A message that can no longer be rewound gets a line, not a second picker.
    setTimeout(() => {
      if (step === at && busy) {
        toasts.show({ title: "That message cannot be rewound", body: "The conversation shows why.", level: "warn" });
        done(false);
      }
    }, 4000);
  }

  async function dismissOpen() {
    if (promptId && fields && !fields.resolved) await send(session, { type: "answer", request_id: promptId, dismiss: true });
  }

  async function back() {
    await dismissOpen();
    picked = undefined;
    autoPicked = true;
    await start();
  }

  function done(ok: boolean) {
    releaseAll();
    dlg?.close();
    onclose(ok);
  }

  async function cancel() {
    await dismissOpen();
    done(false);
  }

  $effect(() => {
    const d = dlg;
    d?.showModal();
    void start();
    return releaseAll;
  });

  const nice: Record<string, string> = {
    "Files and conversation": "The files and the conversation both go back to before this message.",
    "Files and conversation, keeping a note": "A note: Kyro writes about 300 words on what was tried, so the next try starts wiser.",
    "Conversation, keeping a note": "The files stay as they are now; the conversation goes back, with the note.",
    "Conversation only": "The files stay as they are now.",
    "Files only": "The conversation stays; the files go back.",
    "All of it": "A copy of the whole conversation.",
  };

  // A message as a choice: quoted (the Dialogs board's Before “Add a dark
  // mode toggle…”), so it does not read as part of the sentence.
  function shownLabel(label: string): string {
    if (kind === "fork" && label.startsWith("Before ")) return `Before “${firstLine(label.slice(7), 60).replace(/ …$/, "…")}”`;
    return label;
  }

  const title = $derived(
    kind === "fork" ? "Fork a new session from where?" : step === 1 ? "Go back to before which message?" : `Rewind to before: “${firstLine(chosenText || message || "", 70)}”`,
  );

  function keys(e: KeyboardEvent) {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    const i = options.findIndex((o) => o.id === picked);
    const next = options[(i + (e.key === "ArrowDown" ? 1 : -1) + options.length) % options.length];
    if (next) picked = next.id;
    e.preventDefault();
  }
</script>

<dialog
  bind:this={dlg}
  class="kdp rd kdp-dialog-in"
  aria-labelledby="kdp-rd-t"
  oncancel={(e) => {
    e.preventDefault();
    void cancel();
  }}
  onkeydown={keys}
>
  <div class="top">
    <span class="kicker">
      <Icon name={kind === "fork" ? "fork" : "rewind"} size={14} />
      {kind === "fork" ? "Fork" : `Rewind · step ${step} of 2`}
      {#if kind === "rewind"}<span class="dots" aria-hidden="true"><span class={[step === 1 && "on"]}></span><span class={[step === 2 && "on"]}></span></span>{/if}
    </span>
    <button type="button" class="kdp-btn icon small" aria-label="Close" onclick={cancel}><Icon name="close" size={16} /></button>
  </div>
  <h2 id="kdp-rd-t">{title}</h2>
  <!-- step 2: when it was sent and what goes back (the engine's note) -->
  {#if kind === "rewind" && step === 2 && fields?.note}<p class="sent">{fields.note}</p>{/if}

  {#if busy && !options.length}
    <p class="wait"><Icon name="spinner" spin />Asking the session…</p>
  {:else}
    <div class="opts" role="radiogroup" aria-labelledby="kdp-rd-t">
      {#each options as o (o.id)}
        <label class={["opt", picked === o.id && "on", o.disabled && "off"]}>
          <input type="radio" name="kdp-rd" value={o.id} checked={picked === o.id} disabled={o.disabled || busy} onchange={() => (picked = o.id)} />
          <span class="radio" aria-hidden="true"></span>
          <span class="words">
            <span class="lbl">{shownLabel(o.label)}</span>
            {#if nice[o.label] || o.description}<span class="desc">{nice[o.label] ?? o.description}</span>{/if}
            {#if nice[o.label] && o.description && kind === "rewind" && step === 1}<span class="desc">{o.description}</span>{/if}
          </span>
        </label>
      {/each}
    </div>
  {/if}

  <p class="info">
    <Icon name="info" size={14} />
    {#if kind === "fork"}
      The original session is kept. Files are not touched. A message you fork from comes back into the message box to change.
    {:else}
      The message goes back into the message box. Esc while the note is written rewinds without it.
    {/if}
  </p>

  <div class="foot">
    <span class="hint">↑↓ choose · Enter {kind === "fork" ? "forks" : "rewinds"} · Esc closes</span>
    {#if kind === "rewind" && step === 2}
      <button type="button" class="kdp-btn" onclick={back} disabled={busy}><Icon name="chevron-left" size={14} />Back</button>
    {/if}
    <button type="button" class="kdp-btn primary" onclick={answer} disabled={busy || !picked}>
      <Icon name={kind === "fork" ? "fork" : "rewind"} size={14} />{kind === "fork" ? "Fork" : step === 1 ? "Next" : "Rewind"}
    </button>
  </div>
</dialog>

<style>
  .rd {
    width: min(560px, calc(100vw - 32px));
    max-height: calc(100vh - 64px);
    padding: 24px;
    border: 1px solid var(--p-line);
    border-radius: 16px;
    background: var(--p-s2);
    color: var(--p-text);
    box-shadow: var(--p-shadow-dialog);
    margin-top: 120px;
    overflow: auto;
  }
  .rd[open] {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .rd::backdrop {
    background: var(--p-scrim, rgba(3, 7, 16, 0.62));
  }
  .top {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .kicker {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font: 600 11px/16px var(--p-ui);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--p-text-2);
  }
  .dots {
    display: inline-flex;
    gap: 4px;
    margin-left: 4px;
  }
  .dots span {
    width: 6px;
    height: 6px;
    border-radius: 3px;
    background: var(--p-line-strong);
  }
  .dots span.on {
    width: 14px;
    background: var(--p-cyan);
  }
  h2 {
    margin: 0;
    font: 600 17px/22px var(--p-ui);
  }
  .sent {
    margin: -6px 0 0;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-2);
  }
  .wait {
    margin: 0;
    display: flex;
    gap: 8px;
    align-items: center;
    color: var(--p-text-2);
    font: 400 13px/20px var(--p-ui);
  }
  .opts {
    display: flex;
    flex-direction: column;
    gap: 8px;
    max-height: 50vh;
    overflow: auto;
  }
  .opt {
    position: relative;
    display: flex;
    align-items: flex-start;
    gap: 12px;
    padding: 12px 14px;
    border: 1px solid var(--p-line);
    border-radius: 10px;
    cursor: pointer;
  }
  .opt:hover {
    background: var(--p-s3);
  }
  .opt.on {
    border-color: var(--p-cyan);
    background: var(--p-sel);
  }
  .opt.off {
    opacity: 0.45;
    cursor: default;
  }
  .opt input {
    position: absolute;
    opacity: 0;
    pointer-events: none;
  }
  .radio {
    width: 16px;
    height: 16px;
    flex: none;
    margin-top: 2px;
    border-radius: 50%;
    border: 1.5px solid var(--p-line-strong);
  }
  .on .radio {
    border-color: var(--p-cyan);
    background: radial-gradient(circle, var(--p-cyan) 0 4px, transparent 4.5px);
  }
  .opt:has(input:focus-visible) {
    outline: 2px solid var(--p-cyan);
    outline-offset: 2px;
  }
  .words {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .lbl {
    font: 600 14px/20px var(--p-ui);
    overflow-wrap: anywhere;
  }
  .desc {
    font: 400 13px/18px var(--p-ui);
    color: var(--p-text-2);
  }
  .info {
    margin: 0;
    display: flex;
    gap: 8px;
    font: 400 13px/20px var(--p-ui);
    color: var(--p-text-2);
  }
  .info :global(.kdp-icon) {
    margin-top: 3px;
  }
  .foot {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .hint {
    flex: 1;
    font: 400 12px/16px var(--p-ui);
    color: var(--p-text-3);
  }
</style>
