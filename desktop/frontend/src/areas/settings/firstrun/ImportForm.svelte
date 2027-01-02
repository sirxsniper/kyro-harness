<script lang="ts">
  // "Import from Kyro Code" (FirstRun board's card, and Settings › Updates and
  // about): what Kyro Code's folder holds, with checkboxes, copied into Kyro
  // Desktop's home. Kyro Code's folder is only read; its Kyro sign-ins are
  // not copied (one app's sign-in), so they say "sign in again".
  import type { Backend, ImportChoice, ImportOffer, ImportResult } from "../../../lib/contract";
  import Icon from "../ui/Icon.svelte";

  let {
    backend,
    offer,
    onnotnow,
    ondone,
    notNow = "Not now",
  }: {
    backend: Backend;
    offer: ImportOffer;
    onnotnow: () => void;
    ondone: (r: ImportResult) => void;
    notNow?: string;
  } = $props();

  // svelte-ignore state_referenced_locally (the choices start from the offer as it came)
  let pick = $state({
    servers: offer.servers.some((s) => !s.exists),
    instructions: false,
    extras: false,
    mcp: false,
    exa: offer.exaKey,
    settings: offer.settings,
  });
  let busy = $state(false);
  let error = $state("");

  const newServers = $derived(offer.servers.filter((s) => !s.exists));
  const signedIn = $derived(offer.servers.filter((s) => s.signedIn));
  const extras = $derived(offer.skills + offer.commands + offer.agents + offer.guides);

  function plural(n: number, one: string, many: string) {
    return `${n} ${n === 1 ? one : many}`;
  }
  const plugins = (n: number) => plural(n, "import", "imports");

  async function go() {
    busy = true;
    error = "";
    const choice: ImportChoice = {
      servers: pick.servers ? newServers.map((s) => s.name) : [],
      instructions: pick.instructions && offer.instructions,
      // shared: Kyro Desktop uses Kyro Code's memory itself, nothing to copy
      memory: pick.instructions && offer.memory > 0 && !offer.memory_shared,
      skills: pick.extras && offer.skills > 0,
      commands: pick.extras && offer.commands > 0,
      agents: pick.extras && offer.agents > 0,
      guides: pick.extras && offer.guides > 0,
      mcpServers: pick.mcp && offer.mcpServers > 0,
      plugins: pick.mcp && offer.plugins > 0,
      exaKey: pick.exa && offer.exaKey,
      settings: pick.settings && offer.settings,
    };
    try {
      ondone(await backend.import(choice));
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

  const nothing = $derived(!pick.servers && !pick.instructions && !pick.extras && !pick.mcp && !pick.exa && !pick.settings);
</script>

{#snippet box(on: boolean)}
  <span class={["cb", { on }]} aria-hidden="true">{#if on}<Icon name="check" size={12} />{/if}</span>
{/snippet}

<div class="choices" role="group" aria-label="What to import from Kyro Code">
  {#if newServers.length}
    <label class="ch">
      <input type="checkbox" class="sr" bind:checked={pick.servers} />{@render box(pick.servers)}
      <span class="t">Servers and keys</span>
      <span class="n">({newServers.map((s) => s.name).join(", ")})</span>
    </label>
  {/if}
  {#if offer.memory_shared}
    {#if offer.instructions}
      <label class="ch">
        <input type="checkbox" class="sr" bind:checked={pick.instructions} />{@render box(pick.instructions)}
        <span class="t">Your instructions</span>
      </label>
    {/if}
    {#if offer.memory}
      <p class="ch shared" data-kind="memory-shared"><Icon name="check" size={14} /><span class="t">Memory: shared with Kyro Code</span><span class="n">(nothing to copy)</span></p>
    {/if}
  {:else if offer.instructions || offer.memory}
    <label class="ch">
      <input type="checkbox" class="sr" bind:checked={pick.instructions} />{@render box(pick.instructions)}
      <span class="t">Your instructions and memory</span>
      {#if offer.memory}<span class="n">({plural(offer.memory, "note", "notes")})</span>{/if}
    </label>
  {/if}
  {#if extras}
    <label class="ch">
      <input type="checkbox" class="sr" bind:checked={pick.extras} />{@render box(pick.extras)}
      <span class="t">Skills, commands, agents and guides</span>
      <span class="n">({extras})</span>
    </label>
  {/if}
  {#if offer.mcpServers || offer.plugins}
    <label class="ch">
      <input type="checkbox" class="sr" bind:checked={pick.mcp} />{@render box(pick.mcp)}
      <span class="t">MCP servers and plugins</span>
      <span class="n">({offer.mcpServers + offer.plugins})</span>
    </label>
  {/if}
  {#if offer.plugins_shared}
    <!-- Kyro Code's imports: Kyro Desktop loads them from Kyro Code's folder itself; a copy would replace them -->
    <p class="ch shared" data-kind="imports-shared"><Icon name="check" size={14} /><span class="t">Skills added from links: shared with Kyro Code</span><span class="n">({plugins(offer.plugins_shared)}, nothing to copy)</span></p>
  {/if}
  {#if offer.exaKey}
    <label class="ch">
      <input type="checkbox" class="sr" bind:checked={pick.exa} />{@render box(pick.exa)}
      <span class="t">Web search key (Exa)</span>
      <span class="n">(optional: only the fallback)</span>
    </label>
  {/if}
  {#if offer.settings}
    <label class="ch">
      <input type="checkbox" class="sr" bind:checked={pick.settings} />{@render box(pick.settings)}
      <span class="t">Other settings</span>
      <span class="n">(never Bypass as the start mode)</span>
    </label>
  {/if}
</div>
{#if signedIn.length}
  <p class="sign">
    <Icon name="info" size={14} />
    <span>
      {signedIn.map((s) => s.name + (s.account ? ` (${s.account})` : "")).join(", ")}: Kyro sign-ins are not copied, as a shared one would sign Kyro Code out.
      Sign in again in Kyro Desktop: it takes a code in your browser.
    </span>
  </p>
{/if}
{#if error}<p class="err" role="alert">{error}</p>{/if}
<div class="btns">
  <button type="button" class="btn" onclick={onnotnow}>{notNow}</button>
  <button type="button" class="btn primary" disabled={busy || nothing} onclick={go}>
    {#if busy}<Icon name="spinner" spin size={14} />{/if}Import
  </button>
</div>

<style>
  .choices {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 18px;
  }
  .ch {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    min-height: 32px;
    font: 500 13px/18px var(--k-font);
    color: var(--k-text);
    cursor: pointer;
  }
  .ch:has(input:focus-visible) .cb {
    outline: 2px solid var(--k-cyan);
    outline-offset: 2px;
  }
  .cb {
    width: 16px;
    height: 16px;
    flex: none;
    border-radius: 4px;
    border: 1.5px solid var(--k-line-strong);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--k-on-cyan);
  }
  .cb.on {
    background: var(--k-cyan);
    border-color: var(--k-cyan);
  }
  .n {
    font-weight: 400;
    color: var(--k-text3);
  }
  .ch.shared {
    margin: 0;
    cursor: default;
  }
  .ch.shared :global(svg) {
    color: var(--k-ok);
  }
  .sign {
    margin: 0;
    display: flex;
    gap: 8px;
    align-items: flex-start;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-text2);
  }
  .sign :global(svg) {
    margin-top: 2px;
    color: var(--k-text3);
  }
  .err {
    margin: 0;
    font: 400 12.5px/18px var(--k-font);
    color: var(--k-bad);
  }
  .btns {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
</style>
