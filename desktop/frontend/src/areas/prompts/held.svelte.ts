// Typing kept in the message while a card waits (design spec 6h; the
// terminal's holdKey and heldRow): keys typed in the first 600 ms after a
// card appears, or while the message is being written, go into the message,
// not the card, and come back to the message box when the card is answered.

import { SvelteMap, SvelteSet } from "svelte/reactivity";

/** The message box as it was last typed into (the composer's textarea). */
export const typing = $state({ value: "", at: -Infinity });

let watching = false;

/** Watches the composer's typing: one passive listener, no timers. */
export function watchTyping(): void {
  if (watching || typeof document === "undefined") return;
  watching = true;
  document.addEventListener(
    "input",
    (e) => {
      const el = e.target;
      if (!(el instanceof HTMLTextAreaElement) || !isComposer(el)) return;
      typing.value = el.value;
      typing.at = performance.now();
    },
    { capture: true, passive: true },
  );
}

function isComposer(el: HTMLTextAreaElement): boolean {
  if (el.closest("[data-kdp]")) return false;
  return !!el.closest('[data-testid="composer"]') || /message/i.test(el.getAttribute("aria-label") ?? "");
}

/** Text typed while a card held, per session, waiting for the message box. */
const heldText = new Map<string, string>();

/** Gives the message box the text typed while a card held (and forgets it). */
export function takeHeld(session: string): string {
  const t = heldText.get(session) ?? "";
  heldText.delete(session);
  return t;
}

/** Hands held text back: kept for takeHeld, and told to the composer
 * (window event kd:composer-append {session, text}). */
export function giveBack(session: string, text: string): void {
  if (!text) return;
  heldText.set(session, (heldText.get(session) ?? "") + text);
  window.dispatchEvent(new CustomEvent("kd:composer-append", { detail: { session, text } }));
}

/** A key that writes into a message: a character, a space or a backspace. */
export function typedKey(e: KeyboardEvent): boolean {
  if (e.ctrlKey || e.metaKey || e.altKey) return false;
  return e.key.length === 1 || e.key === "Backspace";
}

/** Prompt ids another area draws itself (a settings dialog showing the
 * picker its row opened): the prompt host leaves them alone. */
export const claimed = new SvelteSet<string>();

/** Prompts the settings window and the first run opened and answer
 * themselves (its list reads among them), and the notices and command
 * output the engine gave back to a change made there: the docked cards and
 * the conversation leave them alone, answered or not. */
export const settingsPrompts = new SvelteSet<string>();

/** Sessions whose composer popover waits on a box it asked the engine for
 * (a /settings row's picker it answers itself, a model's load question): a
 * picker then is the popover's, so no card docks over the composer (which
 * would close the popover). By session id, how many such asks are open. */
export const popoverAsks = new SvelteMap<string, number>();

/** Runs f while a popover of the session waits on a box it asked for. */
export async function popoverAsking<T>(session: string, f: () => Promise<T>): Promise<T> {
  popoverAsks.set(session, (popoverAsks.get(session) ?? 0) + 1);
  try {
    return await f();
  } finally {
    const n = (popoverAsks.get(session) ?? 1) - 1;
    if (n > 0) popoverAsks.set(session, n);
    else popoverAsks.delete(session);
  }
}

/** A prompt the conversation leaves out once answered: another area drew it. */
export function drawnElsewhere(id: string): boolean {
  return claimed.has(id) || settingsPrompts.has(id);
}

export function claimPrompt(id: string): () => void {
  claimed.add(id);
  return () => claimed.delete(id);
}

/** What a card asks of its host before it acts on a key or a click. */
export interface Gate {
  /** Keys typed now go into the message: the card is settling, or typing holds it. */
  holding(): boolean;
  /** The card has only just appeared: clicks wait too. */
  settling(): boolean;
  /** A key while holding: a typed one is kept for the message. */
  hold(e: KeyboardEvent): void;
  /** The card took a key: typing no longer holds it. */
  take(): void;
}

/** An answer to the open prompt (CONTRACT 5.4). */
export interface Answer {
  option_id?: string;
  text?: string;
  action?: string;
  dismiss?: boolean;
}

/** Scrolls the conversation behind a card (PgUp, PgDn, Shift ↑ ↓). */
export function scrollBehind(e: KeyboardEvent): boolean {
  const by = e.key === "PageUp" ? -0.85 : e.key === "PageDown" ? 0.85 : e.shiftKey && e.key === "ArrowUp" ? -0.15 : e.shiftKey && e.key === "ArrowDown" ? 0.15 : 0;
  if (!by) return false;
  const el = document.querySelector<HTMLElement>('[data-scroll="conversation"], [role="log"][aria-label="Conversation"]');
  if (!el) return false;
  el.scrollBy({ top: by * el.clientHeight });
  e.preventDefault();
  return true;
}
