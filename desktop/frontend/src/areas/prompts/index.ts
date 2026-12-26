// Stub exports so the app builds; the prompts agent replaces them.
// The shell mounts: <PromptHost session={s} /> docked above the composer,
// <DialogHost /> and <ToastHost /> once.
export { default as PromptHost } from "./Stub.svelte";
export { default as DialogHost } from "./Stub.svelte";
export { default as ToastHost } from "./Stub.svelte";
