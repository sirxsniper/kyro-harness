// The settings area: the Settings window and the first-run wizard.
//
// SettingsWindow (the shell's "settings" view, the whole body): every prop
// is optional inside the app, where getApp() gives them: backend, app
// (BootInfo.app), prefs, session (the Session on screen: Kyro's own
// settings are read and changed through it), section ("models",
// "behaviour", "safety", "remote", "extensions", "skills", "memory",
// "instructions", "appearance", "alerts", "keyboard", "updates", or
// another name for one: "keys", "mcp", "otherskills"…), chrome (draw its own title bar with the window
// buttons), onclose (default: back to the conversation).
//
// FirstRun (the whole body while app.firstRun): backend, app, sessions,
// ondone(id) with the session it opened (show it), oncancel (leave the
// wizard). It opens that session itself and draws the engine's first
// steps (trust, connect, sign in, model, mode) as its pages: keep it
// mounted while app.firstRun is true, even once a session exists.
//
// Both are loaded on demand: const m = await import("./areas/settings").
//
// settingsPrompts: the ids of the engine prompts these two open and answer
// themselves (also claimed with the prompts area's claimPrompt while they
// show): the docked cards and the conversation leave them out.

export { default as SettingsWindow } from "./SettingsWindow.svelte";
export { default as FirstRun } from "./firstrun/FirstRun.svelte";
export { settingsPrompts } from "./engine.svelte";
export { sections as settingsSections } from "./sections";
