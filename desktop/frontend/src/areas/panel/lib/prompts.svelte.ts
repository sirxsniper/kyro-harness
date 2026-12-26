// The engine's pickers a panel dialog answers itself (the Sessions view's
// Rewind and Fork dialogs drive /rewind's and /fork's own pickers): the
// prompt host leaves these ids to the panel, so one box is not shown twice.

import { SvelteSet } from "svelte/reactivity";

export const panelPrompts = new SvelteSet<string>();
