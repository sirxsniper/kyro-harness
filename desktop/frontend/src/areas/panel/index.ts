// Stub exports so the app builds; the panel agent replaces them.
// The shell mounts: <RightPanel session={s} /> in the right column;
// <WorkView session={s} />, <ChangesView session={s} />,
// <SessionsView />, <PicturesView session={s} /> as main views.
export { default as RightPanel } from "./Stub.svelte";
export { default as WorkView } from "./Stub.svelte";
export { default as ChangesView } from "./Stub.svelte";
export { default as SessionsView } from "./Stub.svelte";
export { default as PicturesView } from "./Stub.svelte";
