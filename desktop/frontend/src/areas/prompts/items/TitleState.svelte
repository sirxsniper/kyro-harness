<script lang="ts">
  // The window title's state word (design spec 1, 8i): "Working" (with the
  // phase), "Needs you" while a card waits, "Done" until the window shows a
  // turn that ended unseen; nothing while idle. The title bar draws it
  // before the session's name; the backend sets the system title and the
  // taskbar from the same part.
  import type { Session } from "../../../lib/session/store.svelte";
  import { titleWords } from "../logic";

  let { session }: { session?: Session } = $props();
  const w = $derived(titleWords(session?.t.state.desktop?.title, session?.status?.state));
</script>

{#if w.word}<span class={["word", w.tone]} data-kdp="title-state">{w.word}{#if w.phase}<span class="phase">{" · " + w.phase}</span>{/if}</span>{/if}

<style>
  .word {
    font-weight: 600;
    white-space: nowrap;
  }
  .work {
    color: var(--cyan-text);
  }
  .needs {
    color: var(--warn-text);
  }
  .done {
    color: var(--ok-text);
  }
  .phase {
    font-weight: 400;
    color: var(--text-2);
  }
</style>
