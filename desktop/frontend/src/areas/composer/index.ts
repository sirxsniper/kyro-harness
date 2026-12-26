// Stub exports so the app builds; the composer agent replaces them.
// The shell mounts: <Composer session={s} /> under the conversation,
// <CommandPalette /> once (open state in getApp().ui.palette).
export { default as Composer } from "./Stub.svelte";
export { default as CommandPalette } from "./Stub.svelte";
