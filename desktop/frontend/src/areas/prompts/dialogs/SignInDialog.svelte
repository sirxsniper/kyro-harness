<script lang="ts">
  // Signing in while the engine waits (Dialogs board, Sign-in): the Kyro
  // console's device code to confirm in the browser, or an MCP server's page.
  // The engine's wait is a picker (signin.go waitSignIn, mcpsignin.go
  // mcpWaitSignIn): its rows are this dialog's buttons; closing it stops the
  // wait and nothing is saved.
  import type { Item } from "../../../lib/contract";
  import Icon from "../Icon.svelte";
  import Modal from "./Modal.svelte";
  import type { Answer, Gate } from "../held.svelte";
  import { promptsBackend, shell } from "../app";
  import { mcpSignInKept, signInKept } from "../../../lib/ui/kept";
  import { signInParts } from "../logic";
  import { toast } from "../toasts.svelte";

  let { item, pending = false, error = "", gate, answer }: { item: Item<"picker">; pending?: boolean; error?: string; gate: Gate; answer: (a: Answer) => void } = $props();

  const parts = $derived(signInParts(item.fields.title));
  const options = $derived(item.fields.options ?? []);
  const row = (re: RegExp) => options.find((o) => re.test(o.label))?.id;
  const openRow = $derived(row(/^open the page/i));
  const copyRow = $derived(row(/^copy the address/i));
  const pasteRow = $derived(row(/^paste the address/i));
  const stopRow = $derived(row(/^stop/i));
  const address = $derived(parts.direct || parts.address);
  // Where the sign-in is kept: a Kyro account's in a file in the app's
  // signin folder, an MCP server's where the keys go (lib/ui/kept.ts).
  const kept = $derived(parts.kind === "mcp" ? mcpSignInKept(shell()?.info) : signInKept(shell()?.info));

  function pick(id: string | undefined) {
    if (!id || pending || gate.settling()) return;
    answer({ option_id: id });
  }

  async function copy() {
    // The engine copies an MCP page's address itself; the console's address
    // the window copies.
    if (copyRow) return pick(copyRow);
    if (!address) return;
    const b = await promptsBackend();
    await b.clipboardWrite(address).then(
      () => toast({ level: "ok", title: "Copied the address" }),
      (e) => toast({ level: "error", title: "Nothing was copied", body: String(e) }),
    );
  }

  async function openAddress(e: MouseEvent) {
    e.preventDefault();
    if (openRow) return pick(openRow);
    const b = await promptsBackend();
    await b.openExternal(address).catch(() => {});
  }
</script>

<Modal labelledby={item.id + "-t"} describedby={item.id + "-d"} oncancel={() => !pending && answer({ dismiss: true })}>
  <h2 id={item.id + "-t"}>{#if parts.kind === "mcp"}<span class="icon"><Icon name="plug" size={18} /></span>{/if}{parts.title}</h2>
  <div class="body" id={item.id + "-d"}>
    {#if parts.kind === "kyro" && parts.code}
      <div class="code" aria-label={"Code " + parts.code.split("").join(" ")}>{parts.code}</div>
    {/if}
    {#if parts.kind === "kyro" && address}
      <a class="address" href={address} onclick={openAddress}>{address}</a>
    {/if}
    {#if parts.kind === "mcp"}
      <p>The page is on {parts.host || "the server's site"}. Kyro gets the sign-in when the page sends you back.</p>
      {#if parts.address}<code class="address plain">{parts.address}</code>{/if}
    {/if}
    {#if parts.how}<p>{parts.how}</p>{/if}
    {#if parts.note}<p class="note">{parts.note}</p>{/if}
    <div class="wait" role="status">
      <Icon name="spinner" size={14} spin />
      <span>{parts.kind === "kyro" ? "Waiting for you to confirm" : "Waiting for you to sign in"}{parts.expires ? " · " + parts.expires : ""}</span>
    </div>
    <div class="bar" aria-hidden="true"><span class="kd-indet"></span></div>
    {#if parts.kind === "mcp"}
      {#if pasteRow}
        <div class="paste">
          <button type="button" class="kdp-btn small" disabled={pending} onclick={() => pick(pasteRow)}>Paste the address it came back to</button>
          <span class="small">Only if the page could not reach Kyro</span>
        </div>
      {/if}
    {/if}
    <p class="small">{kept}</p>
  </div>
  {#if error}<div class="kdp-error" role="alert">{error}</div>{/if}
  <div class="kdp-buttons">
    <button type="button" class="kdp-btn ghost danger-text left" disabled={pending} onclick={() => (stopRow ? pick(stopRow) : answer({ dismiss: true }))}>Stop</button>
    {#if copyRow || address}<button type="button" class="kdp-btn" disabled={pending} onclick={copy}>Copy the address</button>{/if}
    <!-- svelte-ignore a11y_autofocus -->
    {#if openRow}<button type="button" class="kdp-btn primary" autofocus disabled={pending} onclick={() => pick(openRow)}>Open the page again</button>{/if}
  </div>
</Modal>

<style>
  .icon {
    display: flex;
    color: var(--cyan);
  }
  .body {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .code {
    padding: 16px;
    border-radius: var(--r-card);
    border: 1px solid var(--line);
    background: var(--bg);
    text-align: center;
    font: 600 28px/36px var(--mono);
    letter-spacing: 0.1em;
    color: var(--text);
    user-select: all;
  }
  .address {
    align-self: flex-start;
    font: 400 13px/18px var(--mono);
    color: var(--cyan-text);
    overflow-wrap: anywhere;
  }
  .address.plain {
    color: var(--text-2);
  }
  .note {
    color: var(--warn-text) !important;
  }
  .small {
    margin: 0;
    font-size: 12.5px !important;
    line-height: 18px !important;
    color: var(--text-3) !important;
    overflow-wrap: anywhere;
  }
  .wait {
    display: flex;
    align-items: center;
    gap: 8px;
    font: 500 13px/18px var(--font);
    color: var(--text);
  }
  .wait :global(svg) {
    color: var(--cyan);
  }
  .bar {
    height: 3px;
    border-radius: 2px;
    background: var(--track);
    overflow: hidden;
  }
  .bar span {
    display: block;
    width: 30%;
    height: 100%;
    background: var(--cyan);
  }
  .paste {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 10px;
  }
  .paste .small {
    margin: 0;
  }
</style>
