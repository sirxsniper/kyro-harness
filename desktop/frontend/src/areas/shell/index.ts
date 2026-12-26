// The shell: the window's state and parts. Other areas read the state with
// getApp() (inside a component) and may also send the shell window events
// ("kd:view", "kd:panel-navigate", "kd:thinking", "kd:quit"; app.svelte.ts).
export { App, getApp, setApp, type View, type Toast, type Dialog, type Nav, type RightTab } from "./app.svelte";
export { clock } from "./clock.svelte";
export { openPalette, openPopover, toggleRight, toggleSidebar } from "./actions";
export { mark, working, sameFolder } from "./session";
export { default as Shell } from "./Shell.svelte";
