// A theme of the user's own or a plugin's (Settings › Appearance › Your
// own…) drawn as the window's palette "own": its roles over Kyro's, in
// dark and in light, in one <style> the page keeps (nothing runs after).

import type { UserTheme } from "../contract";

const role = /^[a-z][a-z0-9-]{0,31}$/;
const hex = /^#[0-9a-f]{6}$/i;

function declarations(m: Record<string, string> | undefined): string {
  return Object.entries(m ?? {})
    .filter(([k, v]) => role.test(k) && hex.test(v))
    .map(([k, v]) => `--${k}: ${v.toLowerCase()};`)
    .join(" ");
}

/** The CSS of a theme: its dark roles where the window is dark, its light
 * roles where it is light; a role it leaves out keeps Kyro's. */
export function themeCSS(t: UserTheme): string {
  return (
    `:root[data-palette="own"]:not([data-resolved="light"]) { ${declarations(t.dark)} }\n` +
    `:root[data-palette="own"][data-resolved="light"] { ${declarations(t.light)} }\n`
  );
}

let sheet: HTMLStyleElement | undefined;

/** Draws the theme (or takes the last one away). */
export function applyOwnTheme(t: UserTheme | undefined): void {
  if (!t) {
    sheet?.remove();
    sheet = undefined;
    return;
  }
  if (!sheet) {
    sheet = document.createElement("style");
    sheet.id = "kd-own-theme";
    document.head.appendChild(sheet);
  }
  const css = themeCSS(t);
  if (sheet.textContent !== css) sheet.textContent = css;
}

/** The palette pref's theme id ("own:dusk" is dusk), or "". */
export function ownID(palette: string | undefined): string {
  return palette?.startsWith("own:") ? palette.slice(4) : "";
}
