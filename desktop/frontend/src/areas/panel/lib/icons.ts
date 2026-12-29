// The design's icons the panel draws (design spec 3): 20×20, 1.5 stroke,
// round caps, currentColor. Their paths only; Icon.svelte wraps them.

export const icons = {
  plus: '<path d="M10 4v12M4 10h12"/>',
  search: '<circle cx="9" cy="9" r="5"/><path d="M13 13l3.5 3.5"/>',
  "chevron-down": '<path d="M6 8l4 4 4-4"/>',
  "chevron-up": '<path d="M6 12l4-4 4 4"/>',
  "chevron-right": '<path d="M8 6l4 4-4 4"/>',
  "chevron-left": '<path d="M12 6l-4 4 4 4"/>',
  close: '<path d="M5 5l10 10M15 5L5 15"/>',
  check: '<path d="M4.5 10.5l3.5 3.5 7.5-8"/>',
  more: '<circle cx="5" cy="10" r="1.2" fill="currentColor" stroke="none"/><circle cx="10" cy="10" r="1.2" fill="currentColor" stroke="none"/><circle cx="15" cy="10" r="1.2" fill="currentColor" stroke="none"/>',
  folder: '<path d="M3 6.5A1.5 1.5 0 0 1 4.5 5H8l1.5 1.5h6A1.5 1.5 0 0 1 17 8v6.5a1.5 1.5 0 0 1-1.5 1.5h-11A1.5 1.5 0 0 1 3 14.5z"/>',
  file: '<path d="M5.5 3h6l3.5 3.5v9a1.5 1.5 0 0 1-1.5 1.5h-8A1.5 1.5 0 0 1 4 15.5v-11A1.5 1.5 0 0 1 5.5 3z"/><path d="M11.5 3v3.5H15"/>',
  music: '<path d="M8 15.5V5l8-1.5v10"/><circle cx="6" cy="15.5" r="2"/><circle cx="14" cy="13.5" r="2"/>',
  image: '<rect x="3" y="4" width="14" height="12" rx="2"/><circle cx="7.5" cy="8.5" r="1.5"/><path d="M17 13l-4-4-7 7"/>',
  capture: '<path d="M3 7V5a2 2 0 0 1 2-2h2M13 3h2a2 2 0 0 1 2 2v2M17 13v2a2 2 0 0 1-2 2h-2M7 17H5a2 2 0 0 1-2-2v-2"/><circle cx="10" cy="10" r="2.5"/>',
  terminal: '<rect x="2.5" y="4" width="15" height="12" rx="2"/><path d="M6 8l2.5 2L6 12M10.5 12.5H14"/>',
  text: '<path d="M4 5h12M4 8.5h12M4 12h12M4 15.5h7"/>',
  pen: '<path d="M12.5 4.5l3 3L8 15H5v-3z"/><path d="M11 6l3 3"/>',
  branch: '<circle cx="6" cy="5" r="1.8"/><circle cx="6" cy="15" r="1.8"/><circle cx="14" cy="7" r="1.8"/><path d="M6 6.8v6.4M14 8.8c0 3-8 2-8 4.4"/>',
  changes: '<rect x="2.5" y="2.5" width="15" height="15" rx="3"/><path d="M7 5.5v5M4.5 8h5M10.5 14h5"/>',
  pictures: '<rect x="2.5" y="5" width="12" height="10" rx="1.5"/><path d="M5.5 3h10a2 2 0 0 1 2 2v8"/><path d="M14.5 12.5l-3-3-6 5.5"/>',
  history: '<path d="M3.5 10a6.5 6.5 0 1 0 2-4.7"/><path d="M3 3.5v3h3"/><path d="M10 6.5V10l2.5 1.5"/>',
  rewind: '<path d="M9 6L4 10l5 4z"/><path d="M16 6l-5 4 5 4z"/>',
  fork: '<circle cx="6" cy="4.5" r="1.8"/><circle cx="14" cy="4.5" r="1.8"/><circle cx="10" cy="15.5" r="1.8"/><path d="M6 6.3v1.2c0 2 4 2.5 4 6.2M14 6.3v1.2c0 2-4 2.5-4 6.2"/>',
  undo: '<path d="M7 5L3.5 8.5 7 12"/><path d="M3.5 8.5H12a4.5 4.5 0 0 1 0 9H9"/>',
  redo: '<path d="M13 5l3.5 3.5L13 12"/><path d="M16.5 8.5H8a4.5 4.5 0 0 0 0 9h3"/>',
  export: '<path d="M10 3v9M6 8.5l4 4 4-4M4 15.5h12"/>',
  copy: '<rect x="7" y="7" width="10" height="10" rx="1.5"/><path d="M13 7V4.5A1.5 1.5 0 0 0 11.5 3h-7A1.5 1.5 0 0 0 3 4.5v7A1.5 1.5 0 0 0 4.5 13H7"/>',
  trash: '<path d="M4 6h12M8 6V4h4v2M5.5 6l.8 10a1.5 1.5 0 0 0 1.5 1.4h4.4a1.5 1.5 0 0 0 1.5-1.4L14.5 6"/>',
  play: '<path d="M6.5 4.5v11l9-5.5z"/>',
  pause: '<path d="M7 4.5v11M13 4.5v11"/>',
  refresh: '<path d="M16 10a6 6 0 1 1-1.8-4.3"/><path d="M16.5 3.5v3.5H13"/>',
  warn: '<path d="M10 3l7.5 13.5h-15z"/><path d="M10 8.5v3.5M10 14.3v.2"/>',
  info: '<circle cx="10" cy="10" r="7"/><path d="M10 9v4.5M10 6.5v.2"/>',
  help: '<circle cx="10" cy="10" r="7"/><path d="M8 8a2 2 0 1 1 2.8 1.8c-.5.3-.8.7-.8 1.2v.5M10 14v.1"/>',
  agent: '<path d="M10 2.5l7.5 7.5-7.5 7.5L2.5 10z"/><path d="M10 7l3 3-3 3-3-3z"/>',
  read: '<path d="M10 3l7 7-7 7-7-7z"/>',
  checks: '<circle cx="10" cy="10" r="7"/><path d="M7 10.2l2 2 4-4.4"/>',
  code: '<path d="M7 6l-4 4 4 4M13 6l4 4-4 4"/>',
  script: '<path d="M6 3h8l2.5 2.5V17H6z"/><path d="M9 9l-2 2 2 2M12 9l2 2-2 2"/>',
  globe: '<circle cx="10" cy="10" r="7"/><path d="M3 10h14M10 3c2 2 3 4.5 3 7s-1 5-3 7c-2-2-3-4.5-3-7s1-5 3-7z"/>',
  external: '<path d="M8 4H5.5A1.5 1.5 0 0 0 4 5.5v9A1.5 1.5 0 0 0 5.5 16h9a1.5 1.5 0 0 0 1.5-1.5V12"/><path d="M11 3.5h5.5V9M16.5 3.5L9.5 10.5"/>',
  window: '<rect x="2.5" y="4" width="15" height="12" rx="2"/><path d="M2.5 7.5h15"/>',
  target: '<circle cx="10" cy="10" r="7"/><circle cx="10" cy="10" r="3.5"/>',
  tasks: '<path d="M3.5 5.5l1.5 1.5 2.5-2.5M3.5 13.5l1.5 1.5 2.5-2.5M10 6h6.5M10 14h6.5"/>',
  workflow: '<circle cx="4.5" cy="10" r="1.8"/><circle cx="10" cy="10" r="1.8"/><circle cx="15.5" cy="10" r="1.8"/><path d="M6.3 10h1.9M11.8 10h1.9"/>',
  job: '<path d="M15.5 7A6 6 0 0 0 4.6 7.5M4.5 13a6 6 0 0 0 10.9-.5"/><path d="M15.5 3.5V7H12M4.5 16.5V13H8"/>',
  bench: '<circle cx="10" cy="11" r="6"/><path d="M10 11V8M8 2.5h4M15 5.5l1-1"/>',
  thinking: '<path d="M10 3v14M3.9 6.5l12.2 7M3.9 13.5l12.2-7"/>',
  plug: '<path d="M7 3v4M13 3v4M5 7h10v3a5 5 0 0 1-10 0z"/><path d="M10 15v2.5"/>',
  sparkle: '<path d="M10 3l1.6 5.4L17 10l-5.4 1.6L10 17l-1.6-5.4L3 10l5.4-1.6z"/>',
  note: '<path d="M10 3.5l1.2 4.3 4.3 1.2-4.3 1.2L10 14.5l-1.2-4.3L4.5 9l4.3-1.2z"/>',
  map: '<path d="M3 5l4.5-2 5 2 4.5-2v12l-4.5 2-5-2L3 17z"/><path d="M7.5 3v12M12.5 5v12"/>',
  flag: '<path d="M5 17V3.5M5 4h9l-2 3.5 2 3.5H5"/>',
  stop: '<rect x="5.5" y="5.5" width="9" height="9" rx="1.5" fill="currentColor" stroke="none"/>',
  square: '<rect x="5.5" y="5.5" width="9" height="9" rx="1.5"/>',
  circle: '<circle cx="10" cy="10" r="5"/>',
  dot: '<circle cx="10" cy="10" r="3.5" fill="currentColor" stroke="none"/>',
  dash: '<path d="M6 10h8"/>',
  spinner: '<circle cx="10" cy="10" r="7" stroke-opacity="0.25"/><path d="M17 10a7 7 0 0 0-7-7"/>',
} as const;

export type IconName = keyof typeof icons;

/** A tool's icon and colour role, as the conversation's tool rows draw them. */
export function toolLook(name: string, family?: string, status?: string): { icon: IconName; tone: string } {
  if (status === "error") return { icon: "close", tone: "bad" };
  const n = name.toLowerCase();
  if (/^(make_picture|retouch_picture)/.test(n)) return { icon: "image", tone: "purple" }; // Kyro Cloud's
  if (/^make_song/.test(n)) return { icon: "music", tone: "purple" };
  if (/read|glob|grep|search|find|repo_map|recall|list/.test(n)) return { icon: "read", tone: "accent" };
  if (/edit|write|patch/.test(n)) return { icon: "pen", tone: "orange" };
  if (/shell|command|bash|exec/.test(n)) return { icon: "terminal", tone: "ok" };
  if (/web|fetch/.test(n)) return { icon: "globe", tone: "cyan" };
  if (/screenshot|browser/.test(n)) return { icon: "capture", tone: "purple" };
  if (/verify|check/.test(n)) return { icon: "checks", tone: "ok" };
  if (/try/.test(n)) return { icon: "play", tone: "light" };
  if (/agent/.test(n)) return { icon: "agent", tone: "purple" };
  if (/todo|task/.test(n)) return { icon: "tasks", tone: "accent" };
  if (/workflow/.test(n)) return { icon: "workflow", tone: "accent" };
  if (/job/.test(n)) return { icon: "job", tone: "warn" };
  if (/ask|approve/.test(n)) return { icon: "help", tone: "warn" };
  if (/memory/.test(n)) return { icon: "note", tone: "light" };
  if (/lsp|code/.test(n)) return { icon: "code", tone: "light" };
  if (/skill/.test(n)) return { icon: "sparkle", tone: "light" };
  if (/script/.test(n)) return { icon: "script", tone: "light" };
  switch (family) {
    case "read":
    case "search":
      return { icon: "read", tone: "accent" };
    case "edit":
    case "write":
      return { icon: "pen", tone: "orange" };
    case "command":
      return { icon: "terminal", tone: "ok" };
    case "web":
      return { icon: "globe", tone: "cyan" };
    case "agent":
      return { icon: "agent", tone: "purple" };
  }
  return { icon: "plug", tone: "cyan" };
}
