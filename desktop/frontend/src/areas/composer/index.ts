// The composer area: the message box with its popovers (Options, Attach,
// Context, the history list), the strips above it (activity, compaction,
// queue) and the command palette. The shell mounts <Composer session={s} />
// under the conversation of the session on screen, and <CommandPalette />
// once; the prompts area asks typing.recently() before a card takes the
// focus.
export { default as Composer } from "./Composer.svelte";
export { default as CommandPalette } from "./palette/CommandPalette.svelte";
export { typing } from "./typing.svelte";
export { host as composerHost } from "./host.svelte";
