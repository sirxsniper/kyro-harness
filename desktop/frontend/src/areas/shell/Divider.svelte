<script lang="ts">
  // A column's edge to drag (design spec 5a): the rail 232-360, the right
  // panel 300-560. Arrow keys move it too; the width is kept in prefs when
  // the drag ends.
  let {
    value,
    min,
    max,
    side,
    label,
    onchange,
    ondone,
  }: {
    value: number;
    min: number;
    max: number;
    /** Which column it sizes: the one to its left or to its right. */
    side: "left" | "right";
    label: string;
    onchange: (w: number) => void;
    ondone: (w: number) => void;
  } = $props();

  let start = 0;
  let from = 0;
  let last = 0;
  let frame = 0;

  function down(e: PointerEvent) {
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    start = e.clientX;
    from = value;
    last = value;
  }

  function move(e: PointerEvent) {
    if (!(e.currentTarget as HTMLElement).hasPointerCapture(e.pointerId)) return;
    const d = side === "left" ? e.clientX - start : start - e.clientX;
    last = Math.max(min, Math.min(max, Math.round(from + d)));
    if (frame) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      onchange(last);
    });
  }

  function up(e: PointerEvent) {
    const el = e.currentTarget as HTMLElement;
    if (!el.hasPointerCapture(e.pointerId)) return;
    el.releasePointerCapture(e.pointerId);
    ondone(last);
  }

  function key(e: KeyboardEvent) {
    const d = e.key === "ArrowLeft" ? -16 : e.key === "ArrowRight" ? 16 : 0;
    if (!d) return;
    e.preventDefault();
    const w = Math.max(min, Math.min(max, value + (side === "left" ? d : -d)));
    onchange(w);
    ondone(w);
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  class="divider"
  role="separator"
  aria-orientation="vertical"
  aria-label={label}
  aria-valuenow={value}
  aria-valuemin={min}
  aria-valuemax={max}
  tabindex="0"
  onpointerdown={down}
  onpointermove={move}
  onpointerup={up}
  onpointercancel={up}
  onkeydown={key}></div>

<style>
  .divider {
    width: 6px;
    margin: 0 -3px;
    cursor: col-resize;
    position: relative;
    z-index: 5;
    flex: none;
    touch-action: none;
  }
  .divider:hover::after,
  .divider:focus-visible::after {
    content: "";
    position: absolute;
    inset: 0 2px;
    background: var(--cyan);
    opacity: 0.6;
  }
  .divider:focus-visible {
    outline: none;
  }
</style>
