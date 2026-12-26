// The composer area: the message box with its popovers (Options, Attach,
// Context, the history list), the strips above it (activity, compaction,
// queue) and the command palette. The shell mounts <Composer session={s} />
// under the conversation of the session on screen, and <CommandPalette />
// once. While a card docks (the prompts area's ui.docked) the box keeps
// only the line of what you were writing; keys the card held come back
// with kd:composer-append.
export { default as Composer } from "./Composer.svelte";
export { default as CommandPalette } from "./palette/CommandPalette.svelte";
