// While a reply's words stream in, the window's looping decorations rest
// (styles/motion.css, :root[data-flowing]): the words are what moves then.
// Each loop (the working spinners, the strip's shimmer, the wordmark's
// band, the tile's light, Bypass's ring) runs on the compositor, which
// draws at the screen's rate for as long as one runs, whatever its steps:
// 240 times a second on a 240 Hz screen. With a reply streaming that took
// the GPU process from 31 to 60 presents a second and the window from 17 %
// to 24 % of a core. The loops move on 400 ms after the words stop (a tool
// call, a pause in the stream), so a wait still shows that Kyro works.

const REST_MS = 400;

type Root = { dataset: Record<string, string | undefined> };

let timer: ReturnType<typeof setTimeout> | undefined;
let marked: Root | undefined;

/** A reply's words grew: the loops rest until REST_MS after the last growth. */
export function wordsFlow(root: Root = document.documentElement): void {
  if (timer === undefined || marked !== root) {
    if (marked && marked !== root) delete marked.dataset.flowing;
    root.dataset.flowing = "";
    marked = root;
  } else clearTimeout(timer);
  timer = setTimeout(wordsRest, REST_MS);
}

/** The words stopped (the reply is done): the loops move again now. */
export function wordsRest(): void {
  clearTimeout(timer);
  timer = undefined;
  if (marked) delete marked.dataset.flowing;
  marked = undefined;
}
