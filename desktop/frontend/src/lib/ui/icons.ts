// The app's one icon set (design spec 3): 20×20, 1.5 stroke, round caps
// and joins, currentColor. <Icon name="search" size={16} /> draws one.

export const icons = {
  plus: '<path d="M10 4v12M4 10h12"/>',
  search: '<circle cx="9" cy="9" r="5"/><path d="M13 13l3.5 3.5"/>',
  attach: '<path d="M14.5 9.5l-5.3 5.3a3 3 0 0 1-4.2-4.2l6-6a2 2 0 0 1 2.8 2.8l-6 6a1 1 0 0 1-1.4-1.4l5.3-5.3"/>',
  options: '<path d="M4 6h7M15 6h1M4 14h1M9 14h7"/><circle cx="13" cy="6" r="2"/><circle cx="7" cy="14" r="2"/>',
  send: '<path d="M10 16V4M5 9l5-5 5 5"/>',
  stop: '<rect x="5.5" y="5.5" width="9" height="9" rx="1.5" fill="currentColor" stroke="none"/>',
  "chevron-down": '<path d="M6 8l4 4 4-4"/>',
  "chevron-up": '<path d="M6 12l4-4 4 4"/>',
  "chevron-right": '<path d="M8 6l4 4-4 4"/>',
  "chevron-left": '<path d="M12 6l-4 4 4 4"/>',
  close: '<path d="M5 5l10 10M15 5L5 15"/>',
  check: '<path d="M4.5 10.5l3.5 3.5 7.5-8"/>',
  more: '<circle cx="5" cy="10" r="1.2" fill="currentColor" stroke="none"/><circle cx="10" cy="10" r="1.2" fill="currentColor" stroke="none"/><circle cx="15" cy="10" r="1.2" fill="currentColor" stroke="none"/>',
  settings: '<circle cx="10" cy="10" r="2.5"/><path d="M10 2.5v2M10 15.5v2M2.5 10h2M15.5 10h2M4.7 4.7l1.4 1.4M13.9 13.9l1.4 1.4M4.7 15.3l1.4-1.4M13.9 6.1l1.4-1.4"/>',
  folder: '<path d="M3 6.5A1.5 1.5 0 0 1 4.5 5H8l1.5 1.5h6A1.5 1.5 0 0 1 17 8v6.5a1.5 1.5 0 0 1-1.5 1.5h-11A1.5 1.5 0 0 1 3 14.5z"/>',
  file: '<path d="M5.5 3h6l3.5 3.5v9a1.5 1.5 0 0 1-1.5 1.5h-8A1.5 1.5 0 0 1 4 15.5v-11A1.5 1.5 0 0 1 5.5 3z"/><path d="M11.5 3v3.5H15"/>',
  music: '<path d="M8 15.5V5l8-1.5v10"/><circle cx="6" cy="15.5" r="2"/><circle cx="14" cy="13.5" r="2"/>',
  image: '<rect x="3" y="4" width="14" height="12" rx="2"/><circle cx="7.5" cy="8.5" r="1.5"/><path d="M17 13l-4-4-7 7"/>',
  capture: '<path d="M3 7V5a2 2 0 0 1 2-2h2M13 3h2a2 2 0 0 1 2 2v2M17 13v2a2 2 0 0 1-2 2h-2M7 17H5a2 2 0 0 1-2-2v-2"/><circle cx="10" cy="10" r="2.5"/>',
  clipboard: '<rect x="5" y="4" width="10" height="13" rx="1.5"/><path d="M8 4V3h4v1"/>',
  terminal: '<rect x="2.5" y="4" width="15" height="12" rx="2"/><path d="M6 8l2.5 2L6 12M10.5 12.5H14"/>',
  text: '<path d="M4 5h12M4 8.5h12M4 12h12M4 15.5h7"/>',
  pen: '<path d="M12.5 4.5l3 3L8 15H5v-3z"/><path d="M11 6l3 3"/>',
  at: '<circle cx="10" cy="10" r="3"/><path d="M13 10v1.2a2 2 0 0 0 4 0V10a7 7 0 1 0-2.8 5.6"/>',
  command: '<rect x="2.5" y="2.5" width="15" height="15" rx="3"/><path d="M11.8 6l-3.6 8"/>',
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
  shield: '<path d="M10 2.5l6 2.5v4.5c0 3.8-2.6 6.6-6 8-3.4-1.4-6-4.2-6-8V5z"/>',
  lock: '<rect x="4.5" y="9" width="11" height="8" rx="1.5"/><path d="M7 9V6.5a3 3 0 0 1 6 0V9"/>',
  warn: '<path d="M10 3l7.5 13.5h-15z"/><path d="M10 8.5v3.5M10 14.3v.2"/>',
  info: '<circle cx="10" cy="10" r="7"/><path d="M10 9v4.5M10 6.5v.2"/>',
  help: '<circle cx="10" cy="10" r="7"/><path d="M8 8a2 2 0 1 1 2.8 1.8c-.5.3-.8.7-.8 1.2v.5M10 14v.1"/>',
  bell: '<path d="M5.5 13.5V9a4.5 4.5 0 0 1 9 0v4.5l1.5 1.5H4z"/><path d="M8.5 17h3"/>',
  plug: '<path d="M7 3v4M13 3v4M5 7h10v3a5 5 0 0 1-10 0z"/><path d="M10 15v2.5"/>',
  puzzle: '<path d="M4 7h3a2 2 0 1 1 4 0h3v3a2 2 0 1 1 0 4v3H4v-3a2 2 0 1 0 0-4z"/>',
  sparkle: '<path d="M10 3l1.6 5.4L17 10l-5.4 1.6L10 17l-1.6-5.4L3 10l5.4-1.6z"/>',
  hook: '<path d="M7 3v8a4 4 0 0 0 8 0v-1"/><path d="M13 8l2 2 2-2"/>',
  agent: '<path d="M10 2.5l7.5 7.5-7.5 7.5L2.5 10z"/><path d="M10 7l3 3-3 3-3-3z"/>',
  read: '<path d="M10 3l7 7-7 7-7-7z"/>',
  checks: '<circle cx="10" cy="10" r="7"/><path d="M7 10.2l2 2 4-4.4"/>',
  code: '<path d="M7 6l-4 4 4 4M13 6l4 4-4 4"/>',
  script: '<path d="M6 3h8l2.5 2.5V17H6z"/><path d="M9 9l-2 2 2 2M12 9l2 2-2 2"/>',
  cpu: '<rect x="5" y="5" width="10" height="10" rx="1.5"/><path d="M8 2.5v2.5M12 2.5v2.5M8 15v2.5M12 15v2.5M2.5 8H5M2.5 12H5M15 8h2.5M15 12h2.5"/>',
  memory: '<rect x="2.5" y="6" width="15" height="8" rx="1"/><path d="M5.5 14v2.5M10 14v2.5M14.5 14v2.5M6 9v2M10 9v2M14 9v2"/>',
  gpu: '<rect x="2.5" y="5.5" width="15" height="9" rx="1.5"/><circle cx="12.5" cy="10" r="2.5"/><path d="M5.5 8.5v3M5 14.5v2"/>',
  globe: '<circle cx="10" cy="10" r="7"/><path d="M3 10h14M10 3c2 2 3 4.5 3 7s-1 5-3 7c-2-2-3-4.5-3-7s1-5 3-7z"/>',
  qr: '<rect x="3" y="3" width="5" height="5"/><rect x="12" y="3" width="5" height="5"/><rect x="3" y="12" width="5" height="5"/><path d="M12 12h2v2M17 12v5h-3M12 17v.1"/>',
  phone: '<rect x="6" y="2.5" width="8" height="15" rx="2"/><path d="M9 15h2"/>',
  server: '<rect x="3" y="3.5" width="14" height="5.5" rx="1.5"/><rect x="3" y="11" width="14" height="5.5" rx="1.5"/><path d="M6 6.2h.1M6 13.7h.1"/>',
  cloud: '<path d="M6 16a3.5 3.5 0 0 1-.4-7 4.5 4.5 0 0 1 8.7-1A3.5 3.5 0 0 1 14 16z"/>',
  key: '<circle cx="7" cy="13" r="3.5"/><path d="M9.5 10.5l7-7M14 6l2 2M12 8l1.5 1.5"/>',
  user: '<circle cx="10" cy="7" r="3.5"/><path d="M3.5 17a6.5 6.5 0 0 1 13 0"/>',
  "sidebar-left": '<rect x="2.5" y="3.5" width="15" height="13" rx="2"/><path d="M7.5 3.5v13"/>',
  "sidebar-right": '<rect x="2.5" y="3.5" width="15" height="13" rx="2"/><path d="M12.5 3.5v13"/>',
  flag: '<path d="M5 17V3.5M5 4h9l-2 3.5 2 3.5H5"/>',
  target: '<circle cx="10" cy="10" r="7"/><circle cx="10" cy="10" r="3.5"/>',
  tasks: '<path d="M3.5 5.5l1.5 1.5 2.5-2.5M3.5 13.5l1.5 1.5 2.5-2.5M10 6h6.5M10 14h6.5"/>',
  workflow: '<circle cx="4.5" cy="10" r="1.8"/><circle cx="10" cy="10" r="1.8"/><circle cx="15.5" cy="10" r="1.8"/><path d="M6.3 10h1.9M11.8 10h1.9"/>',
  job: '<path d="M15.5 7A6 6 0 0 0 4.6 7.5M4.5 13a6 6 0 0 0 10.9-.5"/><path d="M15.5 3.5V7H12M4.5 16.5V13H8"/>',
  bench: '<circle cx="10" cy="11" r="6"/><path d="M10 11V8M8 2.5h4M15 5.5l1-1"/>',
  keyboard: '<rect x="2" y="5" width="16" height="10" rx="1.5"/><path d="M5 8h.1M8 8h.1M11 8h.1M14 8h.1M6 12h8"/>',
  theme: '<path d="M10 3a7 7 0 1 0 0 14c1 0 1.5-.7 1.5-1.5 0-1.2-1-1.5-1-2.5s.5-1.5 2-1.5H14a3 3 0 0 0 3-3C17 5.5 14 3 10 3z"/>',
  motion: '<path d="M2.5 10c2-4 3.5-4 5 0s3 4 5 0 3-4 5 0"/>',
  thinking: '<path d="M10 3v14M3.9 6.5l12.2 7M3.9 13.5l12.2-7"/>',
  bolt: '<path d="M11 2.5L4.5 11H10l-1 6.5L15.5 9H10z"/>',
  filter: '<path d="M3.5 4h13l-5 6v5l-3 1.5V10z"/>',
  "triangle-up": '<path d="M10 4l6.5 11.5h-13z" fill="currentColor" stroke="none"/>',
  map: '<path d="M3 5l4.5-2 5 2 4.5-2v12l-4.5 2-5-2L3 17z"/><path d="M7.5 3v12M12.5 5v12"/>',
  book: '<path d="M4 4.5A1.5 1.5 0 0 1 5.5 3H16v12H5.5A1.5 1.5 0 0 0 4 16.5z"/><path d="M4 16.5A1.5 1.5 0 0 0 5.5 18H16"/>',
  note: '<path d="M10 3.5l1.2 4.3 4.3 1.2-4.3 1.2L10 14.5l-1.2-4.3L4.5 9l4.3-1.2z"/>',
  compass: '<circle cx="10" cy="10" r="7"/><path d="M13 7l-1.8 4.2L7 13l1.8-4.2z"/>',
  worktree: '<circle cx="5" cy="4.5" r="1.8"/><circle cx="5" cy="15.5" r="1.8"/><circle cx="15" cy="10" r="1.8"/><path d="M5 6.3v7.4M5 10h8.2"/>',
  host: '<rect x="2.5" y="3.5" width="15" height="10" rx="1.5"/><path d="M7 17h6M10 13.5V17"/>',
  remote: '<circle cx="10" cy="9.5" r="1.5"/><path d="M10 11.5v5M6.5 13a5 5 0 0 1 0-7M13.5 6a5 5 0 0 1 0 7M4 15.5a8.5 8.5 0 0 1 0-12M16 3.5a8.5 8.5 0 0 1 0 12"/>',
  update: '<path d="M10 3v9M6 8.5l4 4 4-4"/><path d="M4 14v1.5A1.5 1.5 0 0 0 5.5 17h9a1.5 1.5 0 0 0 1.5-1.5V14"/>',
  external: '<path d="M8 4H5.5A1.5 1.5 0 0 0 4 5.5v9A1.5 1.5 0 0 0 5.5 16h9a1.5 1.5 0 0 0 1.5-1.5V12"/><path d="M11 3.5h5.5V9M16.5 3.5L9.5 10.5"/>',
  eye: '<path d="M2.5 10s2.7-5 7.5-5 7.5 5 7.5 5-2.7 5-7.5 5-7.5-5-7.5-5z"/><circle cx="10" cy="10" r="2.2"/>',
  window: '<rect x="2.5" y="4" width="15" height="12" rx="2"/><path d="M2.5 7.5h15"/>',
  "sign-out": '<path d="M8 4H5.5A1.5 1.5 0 0 0 4 5.5v9A1.5 1.5 0 0 0 5.5 16H8M12 6.5L15.5 10 12 13.5M15.5 10H8"/>',
  "sign-in": '<path d="M12 4h2.5A1.5 1.5 0 0 1 16 5.5v9a1.5 1.5 0 0 1-1.5 1.5H12M8 6.5L11.5 10 8 13.5M11.5 10H3.5"/>',
  spinner: '<circle cx="10" cy="10" r="7" stroke-opacity="0.25"/><path d="M17 10a7 7 0 0 0-7-7"/>',
  menu: '<path d="M4 6h12M4 10h12M4 14h12"/>',
  "arrow-down": '<path d="M10 4v12M5 11l5 5 5-5"/>',
  "arrow-up": '<path d="M10 16V4M5 9l5-5 5 5"/>',
  "to-top": '<path d="M5 4h10M10 16V8M6 11.5l4-4 4 4"/>',
  "to-end": '<path d="M5 16h10M10 4v8M6 8.5l4 4 4-4"/>',
  square: '<rect x="4.5" y="4.5" width="11" height="11" rx="1.5"/>',
  dot: '<circle cx="10" cy="10" r="3" fill="currentColor" stroke="none"/>',
  ring: '<circle cx="10" cy="10" r="6"/>',
} as const;

export type IconName = keyof typeof icons;

/** The tool rows' icon and colour (design spec 3, "Tool icon and colour map"). */
export function toolLook(name: string, family?: string, status?: string): { icon: IconName; color: string } {
  if (status === "error") return { icon: "close", color: "var(--bad)" };
  const n = name.toLowerCase();
  const by = (icon: IconName, color: string) => ({ icon, color });
  if (/^(read|read_file|find|glob|search|grep|map|repomap|recall|list|ls)/.test(n)) return by("read", "var(--accent)");
  if (/^(write|edit|multi_edit|apply_patch|create_file|write_file|replace)/.test(n)) return by("pen", "var(--orange)");
  if (/^(run_shell|shell|bash|exec|command|powershell)/.test(n)) return by("terminal", "var(--ok)");
  if (/^(web|fetch|web_search|web_fetch|http)/.test(n)) return by("globe", "var(--cyan)");
  if (/^(make_picture|retouch_picture)/.test(n)) return by("image", "var(--purple)"); // Kyro Cloud's
  if (/^make_song/.test(n)) return by("music", "var(--purple)");
  if (/^(screenshot|browser|picture|look)/.test(n)) return by("capture", "var(--purple)");
  if (/^(check|checks|verify|test)/.test(n)) return by("checks", "var(--ok)");
  if (/^try/.test(n)) return by("play", "var(--light)");
  if (/^(agent|task_agent|subagent|delegate)/.test(n)) return by("agent", "var(--purple)");
  if (/^(todo|tasks|task_list|todo_write)/.test(n)) return by("tasks", "var(--accent)");
  if (/^workflow/.test(n)) return by("workflow", "var(--accent)");
  if (/^(job|jobs|bg|background)/.test(n)) return by("job", "var(--warn)");
  if (/^(ask|approve|question|ask_user)/.test(n)) return by("help", "var(--warn)");
  if (/^(memory|save_memory|remember|note)/.test(n)) return by("note", "var(--light)"); // save_memory: old conversations' name
  if (/^(code|lsp|definition|references|symbols)/.test(n)) return by("code", "var(--light)");
  if (/^skill/.test(n)) return by("sparkle", "var(--light)");
  if (/^(script|codemode)/.test(n)) return by("script", "var(--light)");
  switch (family) {
    case "read":
    case "search":
      return by("read", "var(--accent)");
    case "edit":
    case "write":
      return by("pen", "var(--orange)");
    case "command":
      return by("terminal", "var(--ok)");
    case "web":
      return by("globe", "var(--cyan)");
    case "agent":
      return by("agent", "var(--purple)");
  }
  return by("plug", "var(--cyan)");
}
