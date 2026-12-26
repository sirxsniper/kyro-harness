// Tooltips (design spec 4): one shared element in the top layer, shown
// after a short hover or at once on keyboard focus, placed under its
// target by anchor positioning. Use as an attachment:
//   <button {@attach tooltip("Ultracode: extra passes. Click to turn it off.")}>
// Nothing runs until the pointer or the focus reaches a target.

import type { Attachment } from "svelte/attachments";

let tip: HTMLDivElement | undefined;
let owner: HTMLElement | undefined;
let timer: ReturnType<typeof setTimeout> | undefined;

function element(): HTMLDivElement {
  if (tip) return tip;
  tip = document.createElement("div");
  tip.setAttribute("popover", "manual");
  tip.setAttribute("role", "tooltip");
  tip.id = "kd-tooltip";
  tip.className = "kd-tooltip";
  Object.assign(tip.style, {
    inset: "auto",
    margin: "6px 0",
    positionAnchor: "--kd-tip",
    positionArea: "bottom",
    positionTryFallbacks: "flip-block, flip-inline",
    maxWidth: "320px",
    background: "var(--tooltip-bg)",
    color: "var(--tooltip-text)",
    font: "500 12px/16px var(--font)",
    padding: "5px 8px",
    borderRadius: "6px",
    border: "0",
    boxShadow: "0 4px 12px rgba(2,6,16,0.4)",
    pointerEvents: "none",
    whiteSpace: "pre-line",
  } as Partial<CSSStyleDeclaration>);
  document.body.appendChild(tip);
  return tip;
}

function show(el: HTMLElement, text: string) {
  const t = element();
  if (owner && owner !== el) owner.style.removeProperty("anchor-name");
  owner = el;
  el.style.setProperty("anchor-name", "--kd-tip");
  t.textContent = text;
  el.setAttribute("aria-describedby", "kd-tooltip");
  if (!t.matches(":popover-open")) t.showPopover();
}

function hide(el: HTMLElement) {
  clearTimeout(timer);
  timer = undefined;
  if (owner !== el) return;
  el.removeAttribute("aria-describedby");
  el.style.removeProperty("anchor-name");
  owner = undefined;
  if (tip?.matches(":popover-open")) tip.hidePopover();
}

export function tooltip(text: string | undefined): Attachment<HTMLElement> {
  return (el) => {
    if (!text) return;
    const enter = () => {
      clearTimeout(timer);
      timer = setTimeout(() => show(el, text), 500);
    };
    const focus = () => {
      if (el.matches(":focus-visible")) show(el, text);
    };
    const leave = () => hide(el);
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") hide(el);
    };
    el.addEventListener("pointerenter", enter);
    el.addEventListener("pointerleave", leave);
    el.addEventListener("pointerdown", leave);
    el.addEventListener("focus", focus);
    el.addEventListener("blur", leave);
    el.addEventListener("keydown", key);
    return () => {
      hide(el);
      el.removeEventListener("pointerenter", enter);
      el.removeEventListener("pointerleave", leave);
      el.removeEventListener("pointerdown", leave);
      el.removeEventListener("focus", focus);
      el.removeEventListener("blur", leave);
      el.removeEventListener("keydown", key);
    };
  };
}
