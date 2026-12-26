<script lang="ts">
  // "Share this session to your phone" (Dialogs board): the remote-control
  // address as a QR code, the address to copy, and who is watching.
  import { settings } from "../ctx.svelte";
  import Icon from "../ui/Icon.svelte";
  import Modal from "../ui/Modal.svelte";
  import { qr, qrPath } from "./qr";

  let { onclose }: { onclose: () => void } = $props();
  const { engine, backend } = settings();
  const remote = $derived(engine.session?.t.state.desktop?.remote);
  const code = $derived.by(() => {
    if (!remote?.url) return undefined;
    try {
      return qrPath(qr(remote.url));
    } catch {
      return undefined;
    }
  });
  let copied = $state(false);

  const line = $derived.by(() => {
    if (!remote || remote.state === "ended") return "Remote control is off.";
    if (remote.state === "connecting") return "Connecting to the Kyro console…";
    if (remote.state === "retrying") return `Not connected${remote.why ? `: ${remote.why}` : ""}. Kyro tries again by itself.`;
    const n = remote.viewers ?? 0;
    return n === 0 ? "No page is open yet." : `${n} ${n === 1 ? "page" : "pages"} watching.`;
  });

  async function copy() {
    if (!remote?.url) return;
    await backend.clipboardWrite(remote.url).catch(() => undefined);
    copied = true;
    setTimeout(() => (copied = false), 2000);
  }

  function off() {
    void engine.command("remote", "remote-control", "off");
    onclose();
  }
</script>

<Modal title="Share this session to your phone" {onclose}>
  <div class="share">
    <div class="code">
      {#if code}
        <svg width="180" height="180" viewBox="0 0 {code.size} {code.size}" role="img" aria-label="QR code of the address" shape-rendering="crispEdges">
          <rect width={code.size} height={code.size} fill="#fff" />
          <path d={code.d} fill="#0b1324" />
        </svg>
      {:else}
        <div class="wait"><Icon name="spinner" spin size={20} /><span>Waiting for the address…</span></div>
      {/if}
    </div>
    <div class="side">
      <p class="dlg-body">Open this address on your phone or in a browser signed in to your Kyro account.</p>
      {#if remote?.url}
        <!-- the address on the whole width, broken only after a slash; Copy under it -->
        <div class="url">
          <span class="mono">{#each remote.url.split(/(?<=\/)/) as part, i (i)}{part}<wbr />{/each}</span>
          <button type="button" class="btn small" onclick={copy}><Icon name={copied ? "check" : "copy"} size={14} />{copied ? "Copied" : "Copy"}</button>
        </div>
      {/if}
      <p class="state" role="status">{line}</p>
    </div>
  </div>
  {#snippet buttons()}
    <button type="button" class="btn danger" onclick={off}>Turn it off</button>
    <button type="button" class="btn primary" onclick={onclose}>Done</button>
  {/snippet}
</Modal>

<style>
  .share {
    display: flex;
    flex-wrap: wrap;
    gap: 20px;
    align-items: flex-start;
  }
  .code {
    width: 196px;
    height: 196px;
    flex: none;
    padding: 8px;
    border-radius: 12px;
    background: #fff;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .wait {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    color: #45537a;
    font-size: 12.5px;
    text-align: center;
  }
  .side {
    flex: 1 1 220px;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .url {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
    padding: 10px 12px;
    border-radius: 8px;
    background: var(--k-bg);
    border: 1px solid var(--k-line);
  }
  .url .mono {
    align-self: stretch;
    min-width: 0;
    font-size: 12.5px;
    line-height: 18px;
    overflow-wrap: break-word;
    color: var(--k-cyan-text);
  }
  .state {
    margin: 0;
    font: 500 13px/18px var(--k-font);
    color: var(--k-text2);
  }
</style>
