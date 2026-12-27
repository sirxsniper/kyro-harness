// An attachment that calls back once the element comes near the screen:
// lists are read from the engine only when their card is about to be seen.

import type { Attachment } from "svelte/attachments";

export function seen(f: () => void): Attachment<HTMLElement> {
  return (node) => {
    const io = new IntersectionObserver(
      (es) => {
        if (es.some((e) => e.isIntersecting)) f();
      },
      { rootMargin: "400px 0px" },
    );
    io.observe(node);
    return () => io.disconnect();
  };
}
