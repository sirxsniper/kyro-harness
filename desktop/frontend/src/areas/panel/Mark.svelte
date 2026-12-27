<script lang="ts">
  // A state mark (design spec 5f, 8a): ✓ done, a spinner while it works (a
  // still dot when nothing moves), ○ to do, – skipped, ■ stopped, ✗ failed.
  import Icon from "./Icon.svelte";

  /** done, finished, running, doing, todo, pending, skipped, cancelled, stopped, failed, error, waiting */
  let { state, size = 14, moving = true }: { state: string; size?: number; moving?: boolean } = $props();
  const words: Record<string, string> = {
    done: "done",
    finished: "finished",
    running: "running",
    doing: "working on it",
    todo: "to do",
    pending: "to do",
    skipped: "skipped",
    cancelled: "cancelled",
    stopped: "stopped",
    failed: "failed",
    error: "failed",
    waiting: "waiting",
  };
</script>

<span class={["mark", state]} role="img" aria-label={words[state] ?? state}>
  {#if state === "done" || state === "finished"}
    <Icon name="check" {size} />
  {:else if state === "running" || state === "doing"}
    {#if moving}<Icon name="spinner" {size} spin />{:else}<Icon name="dot" {size} />{/if}
  {:else if state === "skipped" || state === "cancelled"}
    <Icon name="dash" {size} />
  {:else if state === "stopped"}
    <Icon name="stop" {size} />
  {:else if state === "failed" || state === "error"}
    <Icon name="close" {size} />
  {:else if state === "waiting"}
    <Icon name="dot" {size} />
  {:else}
    <Icon name="circle" {size} />
  {/if}
</span>

<style>
  .mark {
    display: inline-flex;
    flex: none;
    color: var(--p-text-3);
  }
  .done,
  .finished {
    color: var(--p-ok);
  }
  .running,
  .doing {
    color: var(--p-cyan);
  }
  .stopped,
  .waiting {
    color: var(--p-warn);
  }
  .failed,
  .error {
    color: var(--p-bad);
  }
</style>
