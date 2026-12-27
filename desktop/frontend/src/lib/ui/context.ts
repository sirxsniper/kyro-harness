// The context ramp (design spec 4, context ring): the colour along the way
// to the compaction point p = used / compacts-at, blue, cyan, amber, red;
// past the point red. Without a compaction point the ramp runs to the
// window's end.

const dark = ["#7FA5FF", "#5ED3E0", "#F5B547", "#FF6B5E"];
const light = ["#1E56F0", "#0E7490", "#A15C00", "#B42318"];
const at = [0, 0.45, 0.72, 1];

export function contextColor(p: number, theme: "dark" | "light" = "dark"): string {
  const s = theme === "light" ? light : dark;
  if (!(p > 0)) return s[0];
  if (p >= 1) return s[3];
  let i = 0;
  while (i < at.length - 2 && p > at[i + 1]) i++;
  const t = (p - at[i]) / (at[i + 1] - at[i]);
  return mix(s[i], s[i + 1], t);
}

function mix(a: string, b: string, t: number): string {
  const c = (s: string, i: number) => parseInt(s.slice(1 + 2 * i, 3 + 2 * i), 16);
  return "#" + [0, 1, 2].map((i) => Math.round(c(a, i) + (c(b, i) - c(a, i)) * t).toString(16).padStart(2, "0")).join("").toUpperCase();
}

// One way to write token figures everywhere (the composer, the status bar,
// the Context popover, the Session tab, the welcome, Options): a count of
// tokens with tokens(), a context window with windowSize().

/** A count of tokens: 950, 7.4k (a tenth below 10k), 38k, 412k, 1.2M. */
export function tokens(n: number | undefined): string {
  if (n === undefined || n === null || !isFinite(n)) return "…";
  if (n < 1000) return String(Math.round(n));
  if (n < 9_950) return trim(n / 1000) + "k";
  if (n < 999_500) return Math.round(n / 1000) + "k";
  if (n < 9_950_000) return trim(n / 1_000_000) + "M";
  return Math.round(n / 1_000_000) + "M";
}

/** A context window as people say it, as the engine writes it
 * (provider.ContextSize): a round number of thousands as written (200k),
 * a whole number of 1,024 as its binary size (131,072 is 128k, 262,144 is
 * 256k, 1,048,576 is 1M), else thousands, or tenths of a million. */
export function windowSize(n: number | undefined): string {
  if (n === undefined || n === null || !isFinite(n) || n <= 0) return "…";
  if (n % 1_048_576 === 0) return n / 1_048_576 + "M";
  if (n % 1000 !== 0 && n % 1024 === 0) return n / 1024 + "k";
  if (n >= 999_500) return trim(n / 1e6) + "M";
  return Math.round(n / 1000) + "k";
}

/** A token count as every part of the window says it (the status bar, the
 * message box, the context popover, the panel), so one figure reads the
 * same everywhere: tokens() for a number that is known. */
export function tokenCount(n: number): string {
  return tokens(n);
}

function trim(v: number): string {
  return (Math.round(v * 10) / 10).toString();
}

/** A context window's size as the engine names it (provider.ContextSize),
 * windowSize's figure, or nothing when the window is not known (a line that
 * leaves the part out rather than saying "…"). */
export function contextSize(n: number | undefined): string {
  return n !== undefined && n !== null && isFinite(n) && n > 0 ? windowSize(Math.round(n)) : "";
}

/** What the context control says: used, window, left until compaction. */
export function contextFigures(used = 0, max = 0, compactAt = 0) {
  const limit = compactAt > 0 ? compactAt : max;
  const p = limit > 0 ? used / limit : 0;
  const left = Math.max(0, limit - used);
  return {
    p,
    left,
    past: compactAt > 0 && used >= compactAt,
    leftText: compactAt > 0 ? (used >= compactAt ? "compacts at its next step" : `${tokens(left)} left until compaction`) : `${tokens(left)} left of the window`,
  };
}
