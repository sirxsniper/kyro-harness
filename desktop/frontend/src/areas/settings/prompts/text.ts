// Reading the engine's prompt texts: the terminal draws them as lines, so
// a picker's title may hold its question, a path and a warning, and the
// sign-in box holds the code and the address in a frame.

/** The first line as the dialog's title, the rest as its text. */
export function splitTitle(s: string): { title: string; body: string } {
  const t = s.trim();
  const i = t.indexOf("\n");
  if (i < 0) return { title: t, body: "" };
  return { title: t.slice(0, i).trim(), body: tidy(t.slice(i + 1)) };
}

/** Text without the terminal's frame characters and spinner glyphs. */
export function tidy(s: string): string {
  return s
    .replace(/[│┃║╭╮╰╯┌┐└┘─━═]+/g, " ")
    .replace(/[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏⣾⣽⣻⢿⡿⣟⣯⣷]/g, "")
    .split("\n")
    .map((l) => l.replace(/\s+$/g, "").replace(/^\s{2,}/, ""))
    .join("\n")
    .replace(/\n{3,}/g, "\n\n")
    .trim();
}

export interface SignInBox {
  code: string;
  address: string;
  direct: string;
  how: string;
  /** "the code works for 9 min" */
  left: string;
}

/** The device-code sign-in box (internal/tui/signin.go signInTitle). */
export function readSignIn(title: string): SignInBox {
  const t = tidy(title);
  const code = /Code\s+([A-Z0-9][A-Z0-9-]{3,})/.exec(t)?.[1] ?? "";
  const address = /Address\s+(\S+)/.exec(t)?.[1] ?? "";
  const direct = /Direct\s+(\S+)/.exec(t)?.[1] ?? "";
  const how = /^(The page is open[^\n]*|Open the address[^\n]*)$/m.exec(t)?.[1] ?? "";
  const left = /the code works for (\d+ min)/.exec(t)?.[1] ?? "";
  return { code, address, direct, how, left };
}

/** "ABCD-EFGH" style code anywhere in a text (sign-in notices). */
export function findCode(s: string): string {
  return /\b([A-Z0-9]{4}-[A-Z0-9]{4})\b/.exec(s)?.[1] ?? "";
}
