// When you last typed in the message box. A card (permission, question)
// that arrives while you type must not take your keys: keys typed in the
// first 600 ms after it appears (1.5 s mid-sentence) go into your message
// (design spec 6h). The prompts area asks typing.recently() before it
// takes the focus.

let last = 0;

export const typing = {
  /** A key went into the message box. */
  key(): void {
    last = Date.now();
  },
  /** You typed in the message box within the last `ms`. */
  recently(ms = 600): boolean {
    return Date.now() - last < ms;
  },
};
