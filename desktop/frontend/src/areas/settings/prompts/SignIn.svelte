<script lang="ts">
  // The Kyro console's device-code sign-in as a dialog (Dialogs board, "Sign
  // in to your Kyro console"): the engine's waiting box drawn as the design.
  // Its two rows stay the engine's: Open the page again, Stop.
  import type { Backend, PromptOption } from "../../../lib/contract";
  import { findOption } from "../engine.svelte";
  import Modal from "../ui/Modal.svelte";
  import Icon from "../ui/Icon.svelte";
  import SignInBox from "./SignInBox.svelte";
  import { settings } from "../ctx.svelte";

  let {
    title,
    options,
    backend,
    onpick,
    ondismiss,
  }: { title: string; options: PromptOption[]; backend: Backend; onpick: (o: PromptOption) => void; ondismiss: () => void } = $props();

  const app = settings()?.app;
  const again = $derived(findOption(options, "Open the page again"));
  const stop = $derived(findOption(options, "Stop"));
</script>

<Modal title="Sign in to your Kyro console" onclose={ondismiss}>
  <SignInBox {title} {backend} place={app} />
  {#snippet buttons()}
    <!-- Stop only stops the waiting: nothing is destroyed, so a plain button (as the first run's) -->
    {#if stop}<button type="button" class="btn" onclick={() => onpick(stop)}>Stop</button>{/if}
    {#if again}<button type="button" class="btn" onclick={() => onpick(again)}><Icon name="external" />Open the page again</button>{/if}
  {/snippet}
</Modal>
