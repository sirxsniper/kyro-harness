# Sandbox

With the sandbox on, the operating system itself holds the shell commands the model runs to the folders they should write to. It is a second line behind the permission checks: those read a command and judge it first, exactly as without the sandbox, and it never turns a question into a yes. It is off by default.

Turn it on in `/settings` → Sandbox (from the next start), or for one run with `kyro --sandbox`. In `~/.kyro/settings.json`:

```json
{
  "sandbox": "on",
  "sandbox_write": ["~/shared/build"]
}
```

`sandbox_write` lists more folders commands may write to, as whole paths. Both are read from your own settings only: a project's settings can neither turn the sandbox off nor open a folder.

`kyro doctor`, `/context` and `/settings` say whether it is on and what this computer can enforce. Where it is on and nothing can be enforced, Kyro says so at every start, and commands run as without it.

## What it covers

The model's shell commands, its background jobs, the project's checks (verify and the workflow's) and the formatters, with everything they start.

They may write to:

- the project folder, and the git folder its repository, worktree or submodule uses
- Kyro's scratch folder (`$KYRO_TMP`) and the system's temporary folders
- the caches build tools use, such as `~/.cache`, `~/go/pkg`, `~/.npm`, `~/.cargo/registry`, `~/.m2/repository` and `~/.gradle/caches`
- the folders in `sandbox_write`

These stay shut, also inside those folders: Kyro's own files (`~/.kyro`), ssh and GnuPG keys, shell start files, your git settings, and the repository's own hooks and `config`. So `git config` for the repository, `git remote add` and `git push -u` cannot save their setting in the sandbox.

Reading stays as it is, but Kyro's keys and sign-ins cannot be read.

## When it stops a command

The result says so in one line, with the path where the output names it. In Ask and Auto the model can then ask to run that one command outside the sandbox: you are asked every time, with no "don't ask again", and saved rules do not answer it. In Bypass and in headless runs, where no one is asked, it is refused.

## Systems

| System | What holds it |
| --- | --- |
| **Linux** | Landlock (Linux 5.13 or newer, not switched off), and for the shut files inside an open folder a mount view of the command's own. Nothing to install. |
| **macOS** | `/usr/bin/sandbox-exec`, which is part of the system. |
| **Windows** | Not covered yet: `on` changes nothing there, and Kyro says so. |

On Linux:

- Where programs may not make a mount view of their own (Ubuntu 24.04 may refuse it, and so do many containers), the folders are still held, but not git's hooks and settings, nor reading Kyro's keys. Kyro names what is not held.
- Only files that exist can be shut inside an open folder. A command could make a new shell start file when the project is your home folder (Kyro warns of that at the start), or a new settings file in the repository's `.git`.
- Before Linux 6.2 a command can empty a file outside by its name; before 5.19 it cannot move a file from one folder to another.
- `sudo` does not work in the sandbox, and `ssh` can refuse the system's own settings there because they no longer show as root's.

## What it does not cover

- The network: a command can still send what it can read.
- Your own `!` commands, hooks, MCP and language servers, the status line's command, and what `/bench` runs.
- Kyro's file tools, which the permission checks cover.
- Commands on another machine (`--host`).
- A program already running outside that takes orders, such as Docker or a build daemon.
- The permissions, owner and times of a file outside, which Landlock does not hold on Linux.
- The hooks and settings of other repositories inside the project.
