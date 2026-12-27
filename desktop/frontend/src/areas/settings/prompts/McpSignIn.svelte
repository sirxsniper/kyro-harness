<script lang="ts">
  // An MCP server's sign-in as a dialog, drawn as the Kyro console's is
  // (Dialogs board): where the page is (not its whole address, which is a
  // long OAuth link), what to do, the wait, and the box's own actions as
  // buttons: Open the page again, Copy the address, Paste the address…,
  // Stop. Closing it stops the wait, as Esc does in the terminal.
  import type { Backend, PromptOption } from "../../../lib/contract";
  import { findOption } from "../engine.svelte";
  import Modal from "../ui/Modal.svelte";
  import Icon from "../ui/Icon.svelte";
  import { readMcpSignIn } from "./text";
  import { settings } from "../ctx.svelte";
  import { mcpSignInKept } from "../../../lib/ui/kept";

  let {
    title,
    options,
    backend,
    onpick,
    ondismiss,
  }: { title: string; options: PromptOption[]; backend: Backend; onpick: (o: PromptOption) => void; ondismiss: () => void } = $props();

  const box = $derived(readMcpSignIn(title));
  // Where the sign-in is kept: where the keys go (lib/ui/kept.ts).
  const kept = mcpSignInKept(settings()?.app);
  const again = $derived(findOption(options, "Open the page again"));
  const copyOpt = $derived(findOption(options, "Copy the address"));
  const paste = $derived(findOption(options, "Paste the address"));
  const stop = $derived(findOption(options, "Stop"));
  let copied = $state(false);
  let copiedTimer: ReturnType<typeof setTimeout> | undefined;

  async function copy() {
    // The address is in the box when the browser did not open: copied here
    // (the window has the clipboard); else the engine copies its own.
    if (box.url) {
      await backend.clipboardWrite(box.url).catch(() => undefined);
      copied = true;
      clearTimeout(copiedTimer);
      copiedTimer = setTimeout(() => (copied = false), 2000);
    } else if (copyOpt) onpick(copyOpt);
  }
</script>

<Modal wide title={box.server ? `Sign in to the MCP server ${box.server}` : "Sign in to the MCP server"} onclose={() => (stop ? onpick(stop) : ondismiss())}>
  {#if box.host}
    <p class="where">The page is on <span class="mono">{box.host}</span></p>
  {/if}
  {#if box.how}<p class="dlg-body">{box.how}</p>{/if}
  {#if box.note}<p class="note" role="status"><Icon name="info" size={14} />{box.note}</p>{/if}
  <p class="wait" role="status">
    <Icon name="spinner" spin />
    <span>Waiting for you to sign in</span>
  </p>
  <div class="bar" aria-hidden="true"><span></span></div>
  <p class="kept">{kept}</p>
  {#snippet buttons()}
    {#if stop}<button type="button" class="btn" onclick={() => onpick(stop)}>Stop</button>{/if}
    {#if paste}<button type="button" class="btn" onclick={() => onpick(paste)}>Paste the address…</button>{/if}
    {#if box.url || copyOpt}
      <button type="button" class="btn" onclick={copy}><Icon name={copied ? "check" : "copy"} size={14} />{copied ? "Copied" : "Copy the address"}</button>
    {/if}
    {#if again}<button type="button" class="btn primary" onclick={() => onpick(again)}><Icon name="external" size={14} />Open the page again</button>{/if}
  {/snippet}
</Modal>

<style>
  .where {
    margin: 0;
    font: 400 14px/22px var(--k-font);
    color: var(--k-text2);
  }
  .where .mono {
    font-size: 13px;
    color: var(--k-cyan-text);
  }
  .note {
    margin: 0;
    display: flex;
    gap: 8px;
    align-items: flex-start;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
  }
  .note :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .wait {
    margin: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    font: 500 13px/18px var(--k-font);
    color: var(--k-text2);
  }
  .kept {
    margin: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text3);
    overflow-wrap: anywhere;
  }
  .bar {
    height: 4px;
    border-radius: 2px;
    background: var(--k-track);
    overflow: hidden;
  }
  .bar span {
    display: block;
    width: 30%;
    height: 100%;
    background: var(--k-cyan);
    animation: kd-indet 1400ms ease-in-out infinite;
  }
</style>
