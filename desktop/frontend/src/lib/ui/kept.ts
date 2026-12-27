// Where Kyro keeps the secrets it saves on this computer, in the user's
// words, exactly as the engine does it:
// - Keys (a server's API key, the Exa key) and MCP sign-ins
//   (internal/config/keys.go StoreKey, internal/mcpauth/store.go): on
//   Windows, Credential Manager ("Kyro Desktop/<name>") only for the
//   installed app's own folder, %APPDATA%\Kyro Desktop (credHome); any other
//   folder (the portable app's, a KYRO_DESKTOP_HOME) keeps them in its
//   keys.json. macOS: the Keychain; Linux: the Secret Service, or keys.json
//   where there is none. A key read from an environment variable ($NAME) is
//   never saved.
// - A Kyro account sign-in (internal/signin/store.go): one file a server in
//   the folder's signin folder, never in Credential Manager.
// On Windows Kyro sets no permissions of its own: a file takes its folder's,
// and only the installed app's folder is in the user's own profile, which
// other accounts on the PC cannot open (config.OnlyYou).

import type { AppInfo } from "../contract";

/** What of the app says where its folder is. */
export type Place = Pick<AppInfo, "platform" | "home" | "portable" | "isolated">;

function join(p: Place, ...parts: string[]): string {
  const sep = p.platform === "windows" ? "\\" : "/";
  return [p.home.replace(/[\\/]+$/, ""), ...parts].join(sep);
}

/** Where a key typed into Kyro is kept: "Windows Credential Manager", or the keys.json it goes to. */
export function keyPlace(p: Place): string {
  if (p.platform === "windows") return !p.portable && !p.isolated ? "Windows Credential Manager" : join(p, "keys.json");
  if (p.platform === "darwin") return "the macOS Keychain";
  return `the Secret Service (${join(p, "keys.json")} where there is none)`;
}

/** The folder the Kyro account sign-ins are kept in, a file for each server. */
export function signinFolder(p: Place): string {
  return join(p, "signin");
}

/** Whether only the user's own account can open the files in the app's folder. */
export function ownFolder(p: Place): boolean {
  return p.platform !== "windows" || (!p.portable && !p.isolated);
}

/** The Kyro account sign-in dialogs' line: where the sign-in is kept, and who can open it. */
export function signInKept(p?: Place): string {
  if (!p) return "Your sign-in is kept in a file in the signin folder of Kyro Desktop's own folder, not in Windows Credential Manager.";
  const where = signinFolder(p);
  if (p.platform !== "windows") return `Your sign-in is kept in a file only you can read, in ${where}.`;
  return ownFolder(p)
    ? `Your sign-in is kept in a file only your Windows account can open, in ${where}.`
    : `Your sign-in is kept in a file in ${where}. Anyone who can open that folder can read it.`;
}

/** An MCP server's sign-in dialog's line: it goes where the keys go. */
export function mcpSignInKept(p?: Place): string {
  if (!p) return "Its sign-in is kept with Kyro's keys, never in a settings file.";
  return `Its sign-in is kept in ${keyPlace(p)}, never in a settings file.`;
}

/** Settings › Models and servers: where the keys and the Kyro account sign-ins are kept. */
export function secretsKept(p: Place): string {
  const keys = keyPlace(p);
  const signins = signinFolder(p);
  if (p.platform === "windows" && !ownFolder(p))
    return `Keys are kept in ${keys}, and Kyro account sign-ins in ${signins}: anyone who can open that folder can read them. Never in a settings file.`;
  const only = p.platform === "windows" ? "only your Windows account can open" : "only you can read";
  return `Keys are kept in ${keys}, and Kyro account sign-ins in files ${only}, in ${signins}. Never in a settings file.`;
}
