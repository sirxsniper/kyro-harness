<script lang="ts">
  // The Kyro console's device code, as the design draws it (Dialogs board):
  // the code, the address, what to do, the wait. Inside the sign-in dialog
  // and the first run's Sign in step.
  import type { Backend } from "../../../lib/contract";
  import Icon from "../ui/Icon.svelte";
  import { readSignIn } from "./text";
  import { signInKept, type Place } from "../../../lib/ui/kept";

  // place: the app's folder, to say where the sign-in is kept (lib/ui/kept.ts).
  let { title, backend, place }: { title: string; backend: Backend; place?: Place } = $props();
  const box = $derived(readSignIn(title));
  let copied = $state(false);

  export async function copy() {
    await backend.clipboardWrite(box.direct || box.address).catch(() => undefined);
    copied = true;
    setTimeout(() => (copied = false), 2000);
  }
</script>

<div class="code" aria-label="The code: {box.code.split('').join(' ')}">{box.code || "········"}</div>
{#if box.address}
  <p class="addr">
    <span class="mono">{box.address}</span>
    <button type="button" class="btn ghost small" onclick={copy}><Icon name={copied ? "check" : "copy"} size={14} />{copied ? "Copied" : "Copy the address"}</button>
  </p>
{/if}
<p class="how">{box.how || "Open the address in a browser, sign in to the console and enter the code."}</p>
<p class="wait" role="status">
  <Icon name="spinner" spin />
  <span>Waiting for you to confirm{box.left ? ` · the code works for ${box.left}` : ""}</span>
</p>
<div class="bar" aria-hidden="true"><span></span></div>
<p class="kept">{signInKept(place)}</p>

<style>
  .code {
    align-self: flex-start;
    font: 600 28px/36px var(--k-mono);
    letter-spacing: 0.1em;
    color: var(--k-text);
    background: var(--k-bg);
    border: 1px solid var(--k-line);
    border-radius: 10px;
    padding: 10px 18px;
    user-select: all;
  }
  .addr {
    margin: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    font: 400 13px/18px var(--k-font);
    color: var(--k-cyan-text);
    overflow-wrap: anywhere;
  }
  .how {
    margin: 0;
    font: 400 14px/22px var(--k-font);
    color: var(--k-text2);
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
