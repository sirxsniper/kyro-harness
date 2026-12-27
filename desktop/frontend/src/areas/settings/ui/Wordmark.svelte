<script lang="ts" module>
  let next = 0;
  // The KYRO pixel letters (spec 1b): 12×6 pixels each, 4 apart.
  const K = ["####....####", "####...####.", "#########...", "#########...", "####...####.", "####....####"];
  const Y = ["####....####", ".####..####.", "..########..", "....####....", "....####....", "....####...."];
  const R = ["###########.", "####....####", "####....####", "###########.", "####...####.", "####....####"];
  const O = [".##########.", "####....####", "####....####", "####....####", "####....####", ".##########."];
  /** Every pixel: its column and row, letter by letter. */
  export const pixels: { x: number; y: number; i: number }[] = [];
  [K, Y, R, O].forEach((rows, l) =>
    rows.forEach((row, y) =>
      [...row].forEach((c, x) => {
        if (c === "#") pixels.push({ x: 16 * l + x, y, i: pixels.length });
      }),
    ),
  );
  const hash = (n: number) => {
    let h = (n * 2654435761) >>> 0;
    h ^= h >>> 15;
    return (h % 1000) / 1000;
  };
</script>

<script lang="ts">
  // The KYRO wordmark with "Desktop" beside it (spec 1b). With `opening`,
  // the 192 pixels drift in once (spec 9c, the logo opening; only transform
  // and opacity), then it is the still SVG; Motion reduced shows it still.
  let { width = 80, word = 13, opening = false }: { width?: number; word?: number; opening?: boolean } = $props();
  const g = `kds-wm-g${++next}`;
  const height = $derived((width * 12) / 60);
  const u = $derived(width / 60);
  let done = $state(false);
  $effect(() => {
    if (!opening) return;
    const t = setTimeout(() => (done = true), 1500);
    return () => clearTimeout(t);
  });
  const still = typeof matchMedia === "function" && (matchMedia("(prefers-reduced-motion: reduce)").matches || document.documentElement.dataset.motion === "reduced");
</script>

<span class="wm" style:gap="{Math.round(word * 0.6)}px">
  {#if opening && !done && !still}
    <span class="dust" role="img" aria-label="Kyro" style:width="{width}px" style:height="{height}px">
      {#each pixels as p (p.i)}
        <span
          class="px"
          style:left="{p.x * u}px"
          style:top="{2 * p.y * u}px"
          style:width="{u + 0.3}px"
          style:height="{2 * u + 0.3}px"
          style:--dx="{(hash(p.i) - 0.5) * 18 * u}px"
          style:--dy="{(hash(p.i + 7) - 0.5) * 7 * u}px"
          style:background="color-mix(in srgb, var(--k-wm-b) {Math.round(((p.x + p.y * 2) / 72) * 100)}%, var(--k-wm-a))"
          style:animation-delay="{Math.round(hash(p.i + 3) * 240 + p.x * 9)}ms"></span>
      {/each}
    </span>
  {:else}
    <svg {width} {height} viewBox="0 0 60 12" role="img" aria-label="Kyro">
      <defs>
        <linearGradient id={g} x1="0" y1="0" x2="60" y2="24" gradientUnits="userSpaceOnUse">
          <stop offset="0" stop-color="var(--k-wm-a)" /><stop offset="1" stop-color="var(--k-wm-b)" />
        </linearGradient>
      </defs>
      <path
        fill={`url(#${g})`}
        d="M0 0h4v2h-4zM8 0h4v2h-4zM0 2h4v2h-4zM7 2h4v2h-4zM0 4h9v2h-9zM0 6h9v2h-9zM0 8h4v2h-4zM7 8h4v2h-4zM0 10h4v2h-4zM8 10h4v2h-4zM16 0h4v2h-4zM24 0h4v2h-4zM17 2h4v2h-4zM23 2h4v2h-4zM18 4h8v2h-8zM20 6h4v2h-4zM20 8h4v2h-4zM20 10h4v2h-4zM32 0h11v2h-11zM32 2h4v2h-4zM40 2h4v2h-4zM32 4h4v2h-4zM40 4h4v2h-4zM32 6h11v2h-11zM32 8h4v2h-4zM39 8h4v2h-4zM32 10h4v2h-4zM40 10h4v2h-4zM49 0h10v2h-10zM48 2h4v2h-4zM56 2h4v2h-4zM48 4h4v2h-4zM56 4h4v2h-4zM48 6h4v2h-4zM56 6h4v2h-4zM48 8h4v2h-4zM56 8h4v2h-4zM49 10h10v2h-10z" />
    </svg>
  {/if}
  <span class="word" style:font-size="{word}px">Desktop</span>
</span>

<style>
  .wm {
    display: inline-flex;
    align-items: flex-end;
  }
  .word {
    font-family: var(--k-display);
    font-weight: 600;
    line-height: 1;
    letter-spacing: 0.02em;
    color: var(--k-text2);
  }
  .dust {
    position: relative;
    display: inline-block;
    flex: none;
  }
  .px {
    position: absolute;
    animation: kd-dust 850ms cubic-bezier(0.2, 0.8, 0.2, 1) both;
  }
  @keyframes kd-dust {
    from {
      opacity: 0;
      transform: translate(var(--dx), var(--dy)) scale(0.3);
    }
    70% {
      opacity: 0.75;
      transform: translate(0, 0) scale(0.42);
    }
    to {
      opacity: 1;
      transform: none;
    }
  }
</style>
