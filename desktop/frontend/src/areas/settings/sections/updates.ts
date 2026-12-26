// Kyro Desktop's own update check, as Settings › Updates and about and the
// first run's welcome say it: the three choices (prefs.updates), what each
// does, and whether this build updates itself at all.

import type { AppInfo, UpdateInfo, UpdateMode } from "../../../lib/contract";

/** The privacy policy: what the check sends. */
export const privacyURL = "https://github.com/sirxsniper/kyro-harness/blob/main/docs/PRIVACY.md";

/** The Updates row's choices, as Kyro Code's /settings › Updates names them. */
export const updateModes: { value: UpdateMode; label: string }[] = [
  { value: "notify", label: "Tell me" },
  { value: "auto", label: "Install on their own" },
  { value: "off", label: "Off" },
];

/**
 * How this build is updated: "installed" asks GitHub as prefs.updates says;
 * "portable" never (a new file is downloaded instead); "build" is a
 * development or isolated build, which never checks either (its updater
 * is off), though the choice is kept.
 */
export function updateKind(app: Pick<AppInfo, "portable"> | undefined, info: Pick<UpdateInfo, "state"> | undefined): "installed" | "portable" | "build" {
  if (app?.portable) return "portable";
  return info?.state === "off" ? "build" : "installed";
}

/** What a choice does, for the row's line. */
export function updateLine(mode: UpdateMode): string {
  switch (mode) {
    case "auto":
      return "Kyro Desktop asks GitHub for a newer version a minute after it starts and every 2 hours, downloads it, and installs it when you quit. The request carries nothing about you or your work.";
    case "off":
      return "Kyro Desktop asks GitHub only when you press Check now.";
    default:
      return "Kyro Desktop asks GitHub for a newer version a minute after it starts and every 2 hours, and tells you here. The request carries nothing about you or your work.";
  }
}
