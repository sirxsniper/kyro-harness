<script lang="ts">
  // The KYRO wordmark with "Desktop" (design spec 1b). It moves only when
  // asked: the opening (once at start), the working band (while the shown
  // session works), the done wave (when a turn ends). Otherwise it is one
  // still SVG.
  import { WORDMARK_PATH, pixels } from "./wordmark";
  import { look } from "./theme.svelte";
  import { tidy } from "./memory";

  let {
    height = 16,
    word = true,
    wordSize = 13,
    working = false,
    play = "",
    onplayed,
  }: {
    height?: number;
    word?: boolean;
    wordSize?: number;
    working?: boolean;
    /** "open" plays the opening, "wave" the done wave; then it is still again. */
    play?: "" | "open" | "wave";
    onplayed?: () => void;
  } = $props();

  const width = $derived((height * 60) / 12);
  const id = "kd-wm-" + Math.random().toString(36).slice(2, 8);
  const light = $derived(look.resolved === "light");
  const ga = $derived(light ? "#1E56F0" : "#7FA5FF");
  const gb = $derived(light ? "#0E7490" : "#5ED3E0");
  const animated = $derived(play !== "" && look.motion !== "off" && look.motion !== "reduced");
  const px = $derived(animated ? pixels(height / 12, ga, gb) : []);
  const letters = `url("data:image/svg+xml,${encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 60 12"><path d="${WORDMARK_PATH}"/></svg>`)}")`;

  $effect(() => {
    if (!play) return;
    if (!animated) {
      onplayed?.();
      return;
    }
    // One timer for the whole run (2.7 s opening, 0.8 s wave): not a tick.
    // The opening's 192 pixels leave their garbage: given back once idle.
    const t = setTimeout(() => (onplayed?.(), tidy()), play === "open" ? 2400 : 900);
    return () => clearTimeout(t);
  });
</script>

<span class="kd-wordmark" style="gap: {Math.round(height / 2)}px; --letters: {letters}">
  {#if animated}
    <span class="px" style="width: {width}px; height: {height}px" role="img" aria-label="Kyro">
      {#each px as p (p.key)}
        {#if play === "open"}
          <span
            class="kd-dust"
            style="left: {p.left}px; top: {p.top}px; width: {p.w}px; height: {p.h}px; background: {p.color}; animation: kd-dust {p.dustDur}ms cubic-bezier(.2,.7,.2,1) {p.dustDelay}ms both; --dx: {p.dx}; --dy: {p.dy}"
            ><span class="kd-flash-px" style="animation: kd-flash 300ms ease-out {p.lockDelay}ms both"></span></span>
        {:else}
          <span class="kd-wave-px" style="left: {p.left}px; top: {p.top}px; width: {p.w}px; height: {p.h}px; background: {p.color}; animation: kd-wave 300ms ease-out {p.waveDelay}ms both"></span>
        {/if}
      {/each}
    </span>
  {:else}
    <span class="mark" style="width: {width}px; height: {height}px">
      <svg {width} {height} viewBox="0 0 60 12" role="img" aria-label={working ? "Kyro, working" : "Kyro"}>
        <defs>
          <linearGradient id="{id}-g" x1="0" y1="0" x2="60" y2="24" gradientUnits="userSpaceOnUse">
            <stop offset="0" stop-color={ga} />
            <stop offset="1" stop-color={gb} />
          </linearGradient>
        </defs>
        <path fill="url(#{id}-g)" d={WORDMARK_PATH} />
      </svg>
      <!-- The working band is a page layer clipped to the letters (not an
           SVG shape): the compositor moves it, so the page is not repainted
           at every frame of the screen while Kyro works. -->
      {#if working}<span class="band-clip" aria-hidden="true"><span class="band kd-band"></span></span>{/if}
    </span>
  {/if}
  {#if word}<span class="word" style="font-size: {wordSize}px">Desktop</span>{/if}
</span>

<style>
  .kd-wordmark {
    display: inline-flex;
    align-items: flex-end;
    flex: none;
  }
  .px {
    position: relative;
    display: inline-block;
  }
  .px > span {
    position: absolute;
  }
  .kd-flash-px {
    position: absolute;
    inset: 0;
    background: #fff;
    opacity: 0;
  }
  .mark {
    position: relative;
    display: block;
    flex: none;
  }
  .mark svg {
    display: block;
  }
  /* the band as the SVG drew it: x -16, y -4, 10 × 20 of the 60 × 12 view,
     skewed about the view's top (y 0) */
  .band-clip {
    position: absolute;
    inset: 0;
    mask: var(--letters) 0 0 / 100% 100% no-repeat;
  }
  .band {
    position: absolute;
    left: -26.667%;
    top: -33.333%;
    width: 16.667%;
    height: 166.667%;
    background: linear-gradient(90deg, rgb(191 210 255 / 0), rgb(255 255 255 / 0.85), rgb(191 210 255 / 0));
    transform-origin: 0 20%;
    transform: skewX(-24deg);
  }
  .word {
    font-family: var(--display);
    font-weight: 600;
    line-height: 1;
    letter-spacing: 0.02em;
    color: var(--text-2);
  }
</style>
