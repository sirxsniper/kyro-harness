// The shared primitives every area builds with (design spec 3, 4, 9).
// Colours come from the tokens (styles/tokens.css); motion from the classes
// in styles/motion.css, which honour the Motion setting.

export { default as Button } from "./Button.svelte";
export { default as Chip } from "./Chip.svelte";
export { default as Icon } from "./Icon.svelte";
export { default as Kbd, formatKeys } from "./Kbd.svelte";
export { default as Menu } from "./Menu.svelte";
export { default as Meter } from "./Meter.svelte";
export { default as Popover } from "./Popover.svelte";
export { default as ProgressBar } from "./ProgressBar.svelte";
export { default as Ring } from "./Ring.svelte";
export { default as Segmented } from "./Segmented.svelte";
export { default as Spinner } from "./Spinner.svelte";
export { default as Tile } from "./Tile.svelte";
export { default as Toggle } from "./Toggle.svelte";
export { default as UltraWave } from "./UltraWave.svelte";
export { default as Wordmark } from "./Wordmark.svelte";
export { icons, toolLook, type IconName } from "./icons";
export type { MenuItem } from "./menu";
export { contextColor, contextFigures, contextSize, tokens, windowSize } from "./context";
export { look } from "./theme.svelte";
export { tooltip } from "./tooltip";
export { ago, duration, bytes, basename, folderName, noModelNotice, resetsAt, weekLimited } from "./format";
