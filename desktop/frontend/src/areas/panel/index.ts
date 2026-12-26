// The panel area (docs/desktop/PLAN.md, F3): the right panel and the views
// that take the conversation's place. The shell mounts:
//   <RightPanel session={s} bind:tab onContext={…} />  in the right column
//   <WorkView session={s} select={item} />             Ctrl E, "Open the work view"
//   <ChangesView session={s} path={file} scope={…} />  Ctrl D, a changed file's link
//   <SessionsView session={s} sessions={store} />      Ctrl H, "All sessions"
//   <PicturesView session={s} />                       the Pictures tab on its own
// The four views load on first use (each wrapper imports its view). Links
// between views go through setPanelHost({navigate}) (or the window event
// "kd:panel-navigate" until it is set). The Sessions view's Rewind and Fork
// dialogs claim the engine pickers they answer (the prompts area's
// claimPrompt), so the prompt host does not show them too.

export { default as RightPanel } from "./RightPanel.svelte";
export { default as WorkView } from "./WorkView.svelte";
export { default as ChangesView } from "./ChangesView.svelte";
export { default as SessionsView } from "./SessionsView.svelte";
export { default as PicturesView } from "./PicturesView.svelte";
export { setPanelHost, type PanelHost, type PanelTab, type PanelView, type NavigateOptions } from "./lib/host.svelte";
