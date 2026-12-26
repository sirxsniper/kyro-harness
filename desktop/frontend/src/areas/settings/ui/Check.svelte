<script lang="ts">
  // The design's checkbox (spec 4, Checkbox): a 16 px box with a tick,
  // over a real checkbox (keys and screen readers), and its label.
  import type { Snippet } from "svelte";
  import Icon from "./Icon.svelte";

  let { checked = $bindable(false), disabled = false, children }: { checked?: boolean; disabled?: boolean; children?: Snippet } = $props();
</script>

<label class={["ck", { off: disabled }]}>
  <input type="checkbox" class="sr" bind:checked {disabled} />
  <span class={["cb", { on: checked }]} aria-hidden="true">{#if checked}<Icon name="check" size={12} />{/if}</span>
  <span class="cl">{@render children?.()}</span>
</label>

<style>
  .ck {
    display: inline-flex;
    align-items: flex-start;
    gap: 10px;
    font: 500 13px/18px var(--k-font);
    color: var(--k-text);
    cursor: pointer;
  }
  .ck.off {
    opacity: 0.55;
    cursor: default;
  }
  .ck:has(input:focus-visible) .cb {
    outline: 2px solid var(--k-cyan);
    outline-offset: 2px;
  }
  .cb {
    width: 16px;
    height: 16px;
    margin-top: 1px;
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
  .cl {
    display: flex;
    flex-direction: column;
  }
</style>
