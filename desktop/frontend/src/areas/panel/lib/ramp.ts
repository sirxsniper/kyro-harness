// The context colour ramp (design spec 4, Context ring): along the way to
// the compaction point, accent → cyan → warn → bad, blended between stops.

type Stop = [number, [number, number, number]];

const dark: Stop[] = [
  [0, [0x7f, 0xa5, 0xff]],
  [0.45, [0x5e, 0xd3, 0xe0]],
  [0.72, [0xf5, 0xb5, 0x47]],
  [1, [0xff, 0x6b, 0x5e]],
];
const light: Stop[] = [
  [0, [0x1e, 0x56, 0xf0]],
  [0.45, [0x0e, 0x74, 0x90]],
  [0.72, [0xa1, 0x5c, 0x00]],
  [1, [0xb4, 0x23, 0x18]],
];

/** The colour at p (used ÷ compacts-at), as #rrggbb. */
export function rampColour(p: number, isLight = false): string {
  const stops = isLight ? light : dark;
  const x = Math.min(Math.max(p, 0), 1);
  let i = 0;
  while (i < stops.length - 2 && x > stops[i + 1][0]) i++;
  const [a, ca] = stops[i];
  const [b, cb] = stops[i + 1];
  const t = b === a ? 0 : (x - a) / (b - a);
  const mix = ca.map((v, k) => Math.round(v + (cb[k] - v) * t));
  return "#" + mix.map((v) => v.toString(16).padStart(2, "0")).join("");
}

/** Whether the window shows its light theme now. */
export function lightTheme(): boolean {
  const r = document.documentElement.dataset.resolved;
  if (r) return r === "light";
  const t = document.documentElement.dataset.theme;
  if (t === "light") return true;
  if (t === "dark") return false;
  return matchMedia("(prefers-color-scheme: light)").matches;
}
