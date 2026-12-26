// Gives the page's garbage back after a burst of work. The page's engine
// collects garbage only as it allocates, so what a burst leaves (the
// opening's 192 dust pixels left about 60 MB, a long reply some more) stays
// in memory for as long as the window sits idle. The window starts WebView2
// with --js-flags=--expose-gc (main.go), and the page asks for one full
// collection once the browser is idle after: the opening, a turn's end, the
// window hidden. Without the flag (the mock in a browser) it does nothing.

let asked = false;

export function tidy(): void {
  const gc = (globalThis as { gc?: () => void }).gc;
  if (!gc || asked) return;
  asked = true;
  const run = () => {
    asked = false;
    gc();
  };
  if (typeof requestIdleCallback === "function") requestIdleCallback(run, { timeout: 4000 });
  else setTimeout(run, 1000);
}
