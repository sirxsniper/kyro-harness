// The text caret rests after a while, as Windows' own caret does (its
// CaretTimeout, 5 s): it blinks while the user types, clicks or moves into
// a field, then stays lit and still. A blinking caret repaints the page
// twice a second for as long as a field has the focus (the composer nearly
// always has), which was most of the idle window's CPU and GPU. One timer,
// started by the user's own action; nothing runs while idle.

const REST_MS = 5000;

export function caretRests(root: HTMLElement = document.documentElement): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const wake = () => {
    if (timer === undefined) root.dataset.caret = "blink";
    else clearTimeout(timer);
    timer = setTimeout(() => {
      timer = undefined;
      delete root.dataset.caret;
    }, REST_MS);
  };
  const events = ["keydown", "pointerdown", "focusin", "input"] as const;
  for (const e of events) document.addEventListener(e, wake, { capture: true, passive: true });
  return () => {
    for (const e of events) document.removeEventListener(e, wake, { capture: true });
    clearTimeout(timer);
    delete root.dataset.caret;
  };
}
