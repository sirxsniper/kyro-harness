// Stub exports so the app builds; the settings agent replaces them.
// The shell mounts: <SettingsWindow /> as a main view (getApp().ui.view
// "settings"), <FirstRun /> when boot says firstRun or no session is open.
export { default as SettingsWindow } from "./Stub.svelte";
export { default as FirstRun } from "./Stub.svelte";
