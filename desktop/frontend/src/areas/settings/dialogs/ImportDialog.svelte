<script lang="ts">
  // Import from Kyro Code, from Settings (offered again after "Not now").
  import type { ImportOffer, ImportResult } from "../../../lib/contract";
  import { settings } from "../ctx.svelte";
  import ImportForm from "../firstrun/ImportForm.svelte";
  import ImportDone from "../firstrun/ImportDone.svelte";
  import Icon from "../ui/Icon.svelte";
  import Modal from "../ui/Modal.svelte";

  let { onclose }: { onclose: () => void } = $props();
  const { backend, engine } = settings();
  let offer = $state<ImportOffer | undefined>();
  let result = $state<ImportResult | undefined>();
  let error = $state("");

  backend
    .importOffer()
    .then((o) => (offer = o))
    .catch((e) => (error = String(e)));

  function done(r: ImportResult) {
    result = r;
    // What was copied shows in Kyro's rows once read again.
    engine.lists = {};
    void engine.refresh();
  }

  const empty = $derived(
    !!offer &&
      !offer.servers.length &&
      !offer.instructions &&
      (!offer.memory || !!offer.memory_shared) &&
      !offer.skills &&
      !offer.commands &&
      !offer.agents &&
      !offer.guides &&
      !offer.mcpServers &&
      !offer.plugins &&
      !offer.exaKey &&
      !offer.settings,
  );
</script>

<Modal title="Import from Kyro Code" {onclose} wide>
  {#if error}
    <p class="dlg-body">Kyro Code's folder could not be read: {error}</p>
  {:else if !offer}
    <p class="dlg-body"><Icon name="spinner" spin size={14} /> Reading Kyro Code's folder…</p>
  {:else if result}
    <ImportDone {result} />
    <div class="dlg-buttons"><button type="button" class="btn primary" onclick={onclose}>Done</button></div>
  {:else if empty}
    <p class="dlg-body">Kyro Code has nothing to copy on this computer{offer.from ? ` (${offer.from})` : ""}.</p>
    <div class="dlg-buttons"><button type="button" class="btn primary" onclick={onclose}>Close</button></div>
  {:else}
    <p class="dlg-body">From <span class="mono">{offer.from}</span>. Nothing is moved; Kyro Code keeps working. Things Kyro Desktop has already stay as they are.</p>
    <ImportForm {backend} {offer} notNow="Cancel" onnotnow={onclose} ondone={done} />
  {/if}
</Modal>
