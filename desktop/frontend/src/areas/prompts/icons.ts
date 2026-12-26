// The prompts area's icons: the design spec's set (section 3), 20×20, drawn
// with a 1.5 stroke in currentColor. Icon.svelte wraps them; only the shapes
// this area uses are here.

export const icons = {
  shield: '<path d="M10 2.5l6 2.5v4.5c0 3.8-2.6 6.6-6 8-3.4-1.4-6-4.2-6-8V5z"/>',
  lock: '<rect x="4.5" y="9" width="11" height="8" rx="1.5"/><path d="M7 9V6.5a3 3 0 0 1 6 0V9"/>',
  check: '<path d="M4.5 10.5l3.5 3.5 7.5-8"/>',
  close: '<path d="M5 5l10 10M15 5L5 15"/>',
  "chevron-down": '<path d="M6 8l4 4 4-4"/>',
  "chevron-right": '<path d="M8 6l4 4-4 4"/>',
  info: '<circle cx="10" cy="10" r="7"/><path d="M10 9v4.5M10 6.5v.2"/>',
  warn: '<path d="M10 3l7.5 13.5h-15z"/><path d="M10 8.5v3.5M10 14.3v.2"/>',
  bench: '<circle cx="10" cy="11" r="6"/><path d="M10 11V8M8 2.5h4M15 5.5l1-1"/>',
  agent: '<path d="M10 2.5l7.5 7.5-7.5 7.5L2.5 10z"/><path d="M10 7l3 3-3 3-3-3z"/>',
  target: '<circle cx="10" cy="10" r="7"/><circle cx="10" cy="10" r="3.5"/>',
  sparkle: '<path d="M10 3l1.6 5.4L17 10l-5.4 1.6L10 17l-1.6-5.4L3 10l5.4-1.6z"/>',
  folder: '<path d="M3 6.5A1.5 1.5 0 0 1 4.5 5H8l1.5 1.5h6A1.5 1.5 0 0 1 17 8v6.5a1.5 1.5 0 0 1-1.5 1.5h-11A1.5 1.5 0 0 1 3 14.5z"/>',
  fork: '<circle cx="6" cy="4.5" r="1.8"/><circle cx="14" cy="4.5" r="1.8"/><circle cx="10" cy="15.5" r="1.8"/><path d="M6 6.3v1.2c0 2 4 2.5 4 6.2M14 6.3v1.2c0 2-4 2.5-4 6.2"/>',
  map: '<path d="M3 5l4.5-2 5 2 4.5-2v12l-4.5 2-5-2L3 17z"/><path d="M7.5 3v12M12.5 5v12"/>',
  search: '<circle cx="9" cy="9" r="5"/><path d="M13 13l3.5 3.5"/>',
  text: '<path d="M4 5h12M4 8.5h12M4 12h12M4 15.5h7"/>',
  phone: '<rect x="6" y="2.5" width="8" height="15" rx="2"/><path d="M9 15h2"/>',
  pen: '<path d="M12.5 4.5l3 3L8 15H5v-3z"/><path d="M11 6l3 3"/>',
  external: '<path d="M8 4H5.5A1.5 1.5 0 0 0 4 5.5v9A1.5 1.5 0 0 0 5.5 16h9a1.5 1.5 0 0 0 1.5-1.5V12"/><path d="M11 3.5h5.5V9M16.5 3.5L9.5 10.5"/>',
  update: '<path d="M10 3v9M6 8.5l4 4 4-4"/><path d="M4 14v1.5A1.5 1.5 0 0 0 5.5 17h9a1.5 1.5 0 0 0 1.5-1.5V14"/>',
  refresh: '<path d="M16 10a6 6 0 1 1-1.8-4.3"/><path d="M16.5 3.5v3.5H13"/>',
  flag: '<path d="M5 17V3.5M5 4h9l-2 3.5 2 3.5H5"/>',
  plug: '<path d="M7 3v4M13 3v4M5 7h10v3a5 5 0 0 1-10 0z"/><path d="M10 15v2.5"/>',
  play: '<path d="M6.5 4.5v11l9-5.5z"/>',
  pause: '<path d="M7 4.5v11M13 4.5v11"/>',
  spinner: '<circle cx="10" cy="10" r="7" stroke-opacity="0.25"/><path d="M17 10a7 7 0 0 0-7-7"/>',
  "triangle-up": '<path d="M10 4l6.5 11.5h-13z" fill="currentColor" stroke="none"/>',
} as const;

export type IconName = keyof typeof icons;
