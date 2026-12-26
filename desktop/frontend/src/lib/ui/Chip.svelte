<script lang="ts">
  // Chips and pills (design spec 4): a button when it acts, else a span.
  import type { Snippet } from "svelte";
  import Icon from "./Icon.svelte";
  import type { IconName } from "./icons";

  export type ChipKind =
    | "ask"
    | "auto"
    | "bypass"
    | "ultra"
    | "uncensored"
    | "warn"
    | "info"
    | "met"
    | "muted"
    | "unasked"
    | "danger"
    | "ok"
    | "code"
    | "role";

  let {
    kind = "muted",
    icon,
    title,
    label,
    onclick,
    pill = false,
    children,
    class: cls = "",
  }: {
    kind?: ChipKind;
    icon?: IconName;
    title?: string;
    label?: string;
    onclick?: (e: MouseEvent) => void;
    /** The mode pill's caps look. */
    pill?: boolean;
    children?: Snippet;
    class?: string;
  } = $props();
</script>

{#if onclick}
  <button type="button" class={["kd-chip", kind, cls, { pill }]} {title} aria-label={label} {onclick}>
    {#if icon}<Icon name={icon} size={12} />{/if}{@render children?.()}
  </button>
{:else}
  <span class={["kd-chip", kind, cls, { pill }]} {title} aria-label={label}>
    {#if icon}<Icon name={icon} size={12} />{/if}{@render children?.()}
  </span>
{/if}

<style>
  .kd-chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 20px;
    padding: 0 7px;
    border-radius: var(--r-status);
    border: 0;
    font: 600 11px/20px var(--font);
    letter-spacing: 0.02em;
    white-space: nowrap;
    flex: none;
    position: relative;
    overflow: hidden;
  }
  .pill {
    letter-spacing: 0.06em;
    font-size: 10.5px;
    font-weight: 700;
  }
  button.kd-chip:hover {
    filter: brightness(1.15);
  }
  .ask {
    background: var(--ask-bg);
    color: var(--text);
  }
  .auto,
  .ok {
    background: var(--ok-bg);
    color: var(--ok-text);
  }
  .bypass {
    background: var(--bypass-grad);
    color: var(--on-fill);
  }
  .ultra {
    background: var(--ultra-bg);
    color: var(--purple);
  }
  .uncensored,
  .warn {
    background: var(--warn-bg);
    color: var(--warn-text);
  }
  .info {
    background: var(--info-bg);
    color: var(--light);
  }
  .met {
    background: var(--info-bg);
    color: var(--ok-text);
  }
  .muted {
    background: var(--surface-3);
    color: var(--text-2);
  }
  .unasked {
    background: var(--purple);
    color: var(--on-fill);
  }
  .danger {
    background: var(--danger-fill);
    border: 1px solid var(--danger-line);
    color: var(--danger-text);
    font-weight: 700;
    letter-spacing: 0.06em;
    line-height: 18px;
  }
  .code {
    background: var(--code-bg);
    border: 1px solid var(--code-line);
    color: var(--cyan-text);
    font: 400 12px/18px var(--mono);
  }
  .role {
    height: auto;
    padding: 0 5px;
    border-radius: var(--r-chip);
    background: var(--ultra-bg);
    color: var(--purple);
    font: 500 12px/18px var(--font);
    letter-spacing: 0;
  }
</style>
