// A throwaway home for Kyro Desktop: the engine's settings.json naming
// the fake model server, the trusted folders, a project with files, and
// a fake Kyro Code folder (~/.kyro) for the import offer.

import { execFileSync } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";

export interface HomeOptions {
  /** The fake server's base URL (http://127.0.0.1:<port>/v1); none: no server set up. */
  server?: string;
  /** The server's name in settings.json ("fake"). */
  serverName?: string;
  /** The chosen model's id ("": none chosen, the session asks). */
  model?: string;
  /** The vision and subagent models ("server/id"). */
  vision?: string;
  subagent?: string;
  /** The project is trusted already (no trust question). Default true. */
  trust?: boolean;
  /** More settings.json fields. */
  settings?: Record<string, unknown>;
  /** No settings.json at all (a first start). */
  noSettings?: boolean;
  /** Files in the project (relative paths). */
  files?: Record<string, string>;
  /** Make the project a git repository with one commit. */
  git?: boolean;
  /** Files of a fake Kyro Code home (relative to ~/.kyro), for the import offer. */
  kyroCode?: Record<string, string>;
  /** The window's own prefs (desktop/prefs.json). */
  prefs?: Record<string, unknown>;
}

export interface Home {
  root: string;
  /** KYRO_DESKTOP_HOME */
  dir: string;
  /** The profile folder the app sees (USERPROFILE, HOME). */
  user: string;
  project: string;
}

export function makeHome(root: string, o: HomeOptions = {}): Home {
  const h: Home = { root, dir: join(root, "home"), user: join(root, "user"), project: join(root, "project") };
  for (const d of [h.dir, h.user, h.project]) mkdirSync(d, { recursive: true });
  if (!o.noSettings) {
    const name = o.serverName ?? "fake";
    const providers = o.server ? [{ name, kind: "openai", base_url: o.server, preset: "custom" }] : [];
    const ref = (s?: string) => {
      const [provider, ...rest] = (s ?? "/").split("/");
      return { provider, model: rest.join("/") };
    };
    const settings: Record<string, unknown> = {
      providers,
      model: o.model && o.server ? { provider: name, model: o.model } : { provider: "", model: "" },
      ...(o.vision ? { vision_model: ref(o.vision) } : {}),
      ...(o.subagent ? { subagent_model: ref(o.subagent) } : {}),
      ...(o.settings ?? {}),
    };
    writeFileSync(join(h.dir, "settings.json"), JSON.stringify(settings, null, 2) + "\n");
  }
  if (o.trust ?? true) {
    writeFileSync(join(h.dir, "trusted.json"), JSON.stringify({ [h.project]: new Date().toISOString() }, null, 2) + "\n");
  }
  for (const [rel, text] of Object.entries(o.files ?? {})) {
    const p = join(h.project, rel);
    mkdirSync(dirname(p), { recursive: true });
    writeFileSync(p, text);
  }
  if (o.git) {
    const env = { ...process.env, HOME: h.user, USERPROFILE: h.user, GIT_CONFIG_NOSYSTEM: "1" };
    const who = ["-c", "user.name=Kyro Test", "-c", "user.email=test@example.invalid"];
    execFileSync("git", ["init", "-q", "-b", "main"], { cwd: h.project, env });
    execFileSync("git", [...who, "add", "-A"], { cwd: h.project, env });
    execFileSync("git", [...who, "commit", "-q", "--allow-empty", "-m", "start"], { cwd: h.project, env });
  }
  for (const [rel, text] of Object.entries(o.kyroCode ?? {})) {
    const p = join(h.user, ".kyro", rel);
    mkdirSync(dirname(p), { recursive: true });
    writeFileSync(p, text);
  }
  if (o.prefs) {
    mkdirSync(join(h.dir, "desktop"), { recursive: true });
    writeFileSync(join(h.dir, "desktop", "prefs.json"), JSON.stringify(o.prefs, null, 2) + "\n");
  }
  return h;
}

/**
 * The environment the app gets: this one, with Kyro Desktop's home and
 * Kyro Code's (the import offer reads it) inside the throwaway folder, so
 * neither the real %APPDATA%\Kyro Desktop nor the real ~/.kyro is ever
 * read or written. The profile folder stays the user's for the window and
 * the session cores (Chromium, WebView2 and the browser tool alike, opens
 * no debugging port when USERPROFILE is not the user's); the core's program
 * that answers Settings gets the throwaway one (KYRO_DESKTOP_TOOL_PROFILE),
 * so the skills it finds in other apps' ~/.claude, ~/.pi … are the test's.
 * Keys, tokens and the ssh agent of the shell that runs the tests never
 * reach the app (a spec passes its own in extra).
 */
export function appEnv(h: Home, extra: Record<string, string> = {}): NodeJS.ProcessEnv {
  const env: NodeJS.ProcessEnv = {};
  const drop = new Set(["KYRO_HOME", "KYRO_DESKTOP_HOME", "KYRO_DESKTOP_CDP_PORT", "KYRO_KILL_SCOPE", "KYRO_DESKTOP_CORE", "KYRO_DESKTOP_TOOL_PROFILE", "SSH_AUTH_SOCK", "SSH_AGENT_PID"]);
  for (const [k, v] of Object.entries(process.env)) {
    if (!drop.has(k.toUpperCase()) && !secretVar.test(k)) env[k] = v;
  }
  // KYRO_NO_LOCAL_SCAN: a first start never asks localhost's model ports (8080 among them)
  return { ...env, KYRO_DESKTOP_HOME: h.dir, KYRO_HOME: join(h.user, ".kyro"), KYRO_DESKTOP_TOOL_PROFILE: h.user, KYRO_KILL_SCOPE: h.root, KYRO_NO_LOCAL_SCAN: "1", ...extra };
}

/** A variable that may hold a key or a sign-in: a model server's or the console's key, a token, a password. */
const secretVar = /(API_?KEY|_KEY$|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIAL|^ANTHROPIC_|^OPENAI_|^CLAUDE_CODE_|^KYRO_API)/i;

/** Makes another project folder in the home's root and trusts it (as the trust question's yes would). */
export function addProject(h: Home, name: string, files: Record<string, string> = {}): string {
  const dir = join(h.root, name);
  mkdirSync(dir, { recursive: true });
  for (const [rel, text] of Object.entries(files)) {
    mkdirSync(dirname(join(dir, rel)), { recursive: true });
    writeFileSync(join(dir, rel), text);
  }
  const p = join(h.dir, "trusted.json");
  let trusted: Record<string, string> = {};
  try {
    trusted = JSON.parse(readFileSync(p, "utf8"));
  } catch {
    /* none yet */
  }
  trusted[dir] = new Date().toISOString();
  writeFileSync(p, JSON.stringify(trusted, null, 2) + "\n");
  return dir;
}

/**
 * A local git repository of skills for the import specs (settings-app-skills):
 * files relative to dir (absolute, in the run folder: never ~), committed on
 * main with a throwaway identity and no user or system git config. Returns
 * dir; a later commitSkillRepo changes it (an update to fetch).
 */
export function makeSkillRepo(dir: string, files: Record<string, string>): string {
  mkdirSync(dir, { recursive: true });
  git(dir, ["init", "-q", "-b", "main"]);
  commitSkillRepo(dir, files, "skills");
  return dir;
}

/** Writes files into a skill repository and commits them. */
export function commitSkillRepo(dir: string, files: Record<string, string>, message = "change"): void {
  for (const [rel, text] of Object.entries(files)) {
    const p = join(dir, rel);
    mkdirSync(dirname(p), { recursive: true });
    writeFileSync(p, text);
  }
  git(dir, ["add", "-A"]);
  git(dir, ["-c", "user.name=Kyro Test", "-c", "user.email=test@example.invalid", "commit", "-q", "-m", message]);
}

function git(dir: string, args: string[]): void {
  // the repository's own folder as HOME: no ~/.gitconfig, no credential helper, nothing asked
  const env = { ...process.env, HOME: dir, USERPROFILE: dir, GIT_CONFIG_NOSYSTEM: "1", GIT_TERMINAL_PROMPT: "0", MSYS_NO_PATHCONV: "1" };
  execFileSync("git", ["-c", "core.autocrlf=false", ...args], { cwd: dir, env, stdio: "ignore", windowsHide: true });
}

/** A SKILL.md with its front matter. */
export function skillFile(name: string, description: string, body = "Do it.\n"): string {
  return `---\nname: ${name}\ndescription: ${description}\n---\n${body}`;
}
