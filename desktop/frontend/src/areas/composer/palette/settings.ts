// The settings rows the command palette finds (design spec 8b): Kyro's own
// (its /settings rows, from the session) and the window's own (theme, text
// size, motion, density, keys …, which only the Settings window keeps: its
// Search settings index), each with the Settings section it opens.

export interface SettingRow {
  key: string;
  label: string;
  value: string;
  section: string;
}

/** The rows that match a typed word (in a label, a value or the index's
 * words), Kyro's first, at most `max`, one per label. */
export function findSettings(word: string, engine: SettingRow[], index: { label: string; section: string; words: string }[], max = 5): SettingRow[] {
  const w = word.trim().toLowerCase();
  if (!w) return [];
  const out: SettingRow[] = [];
  const seen = new Set<string>();
  const add = (r: SettingRow) => {
    const k = r.label.toLowerCase();
    if (seen.has(k) || out.length >= max) return;
    seen.add(k);
    out.push(r);
  };
  for (const r of engine) if ((r.label + " " + r.value).toLowerCase().includes(w)) add(r);
  for (const r of index) if ((r.label + " " + r.words).toLowerCase().includes(w)) add({ key: "window:" + r.label, label: r.label, value: "", section: r.section });
  return out;
}
