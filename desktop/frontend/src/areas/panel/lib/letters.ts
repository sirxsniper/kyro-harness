// A changed file's letter (A added, D deleted, M changed, R moved, C copied,
// U not committed), as git says it. The desktop part's list has no letter,
// so the panel uses the one the last Changes read gave for that path.

const known = new Map<string, string>();

/** Keeps the letters a desktop.changes result gave. */
export function rememberLetters(files: { path: string; status?: string }[]): void {
  for (const f of files) if (f.status) known.set(f.path, f.status);
}

export interface Letter {
  letter: string;
  word: string;
  /** add, del, move, warn or "" (plain). */
  tone: string;
}

export function letterOf(status: string | undefined): Letter {
  switch ((status ?? "M").toUpperCase()[0]) {
    case "A":
      return { letter: "A", word: "Added", tone: "add" };
    case "D":
      return { letter: "D", word: "Deleted", tone: "del" };
    case "R":
      return { letter: "R", word: "Moved", tone: "move" };
    case "C":
      return { letter: "C", word: "Copied", tone: "move" };
    case "U":
    case "?":
      return { letter: "U", word: "Not committed", tone: "warn" };
    default:
      return { letter: "M", word: "Changed", tone: "" };
  }
}

/** Whether a Changes read gave a letter for this path. */
export function knowsLetter(path: string): boolean {
  return known.has(path);
}

/** The letter for a path of the session's list. */
export function fileLetter(path: string, f?: { status?: string; new?: boolean; deleted?: boolean }): Letter {
  if (f?.status) return letterOf(f.status);
  if (f?.new) return letterOf("A");
  if (f?.deleted) return letterOf("D");
  return letterOf(known.get(path));
}
