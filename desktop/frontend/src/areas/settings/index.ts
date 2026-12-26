// The settings area: the Settings window and the first-run wizard.
//
// SettingsWindow props: backend, app (BootInfo.app), prefs (BootInfo.prefs),
// session (the Session on screen: Kyro's own settings are read through it),
// section? ("models", "behaviour", "safety", "remote", "extensions",
// "instructions", "appearance", "alerts", "keyboard", "updates"), chrome?
// (draw its own title bar with window buttons), onclose.
//
// FirstRun props: backend, app, sessions (the Sessions store), ondone(id)
// with the session it opened (show it), oncancel? (leave the wizard).
//
// Load them with a dynamic import (they are not on the first screen):
//   const { SettingsWindow } = await import("./areas/settings");
//
// settingsPrompts: the ids of the engine prompts the Settings window opens
// and answers itself; the docked cards and the conversation leave them out.

export { default as SettingsWindow } from "./SettingsWindow.svelte";
export { default as FirstRun } from "./firstrun/FirstRun.svelte";
export { default as RemoteDialog } from "./dialogs/RemoteDialog.svelte";
export { settingsPrompts } from "./engine.svelte";
export { applyLook } from "./ctx.svelte";
export { sections as settingsSections } from "./sections";
