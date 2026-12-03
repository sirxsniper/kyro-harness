# Install, try and remove

Kyro is one program file. The installer downloads the build for your system from the latest release, checks its checksum, puts it in `~/.kyro/bin` and adds that folder to your PATH. Nothing else is installed.

## Before you start: sign in to GitHub

While the repository is private, the installer needs to sign in to GitHub, and it uses the GitHub CLI for that. Check whether you already have it:

```sh
gh auth status
```

If that prints an account that can see `sirxsniper/kyro-harness`, go straight to your system below. If not:

| System | Install the GitHub CLI | Then |
| --- | --- | --- |
| macOS with Homebrew | `brew install gh` | `gh auth login` |
| macOS without Homebrew | the command below the table | `gh auth login` |
| Windows | `winget install --id GitHub.cli` | open a new terminal, then `gh auth login` |
| Debian, Ubuntu | `sudo apt install gh` | `gh auth login` |
| Fedora | `sudo dnf install gh` | `gh auth login` |

Without Homebrew, GitHub's own installer puts `gh` in `/usr/local/bin` (it asks for your Mac password):

```sh
curl -fsSLo /tmp/gh.pkg https://github.com/cli/cli/releases/download/v2.105.0/gh_2.105.0_macOS_universal.pkg && sudo installer -pkg /tmp/gh.pkg -target /
```

For `gh auth login`, choose GitHub.com, HTTPS, and log in with a web browser. Instead of the CLI you can also put a token that can read the repository in `KYRO_GITHUB_TOKEN`.

## macOS

```sh
curl -fsSL -H "Authorization: Bearer $(gh auth token)" -H "Accept: application/vnd.github.raw" \
  https://api.github.com/repos/sirxsniper/kyro-harness/contents/install.sh | sh
```

Open a new terminal window, then check it:

```sh
kyro version
kyro doctor
```

Kyro looks its best in a terminal with full colour: Ghostty, iTerm2, WezTerm, Kitty or Warp. Apple's Terminal works too, with slightly flatter colours.

Optional extras: `brew install ripgrep` makes search faster on big projects, and Google Chrome (or Chromium, Edge, Brave) lets Kyro take screenshots of web pages it builds.

## Linux

The same command as macOS:

```sh
curl -fsSL -H "Authorization: Bearer $(gh auth token)" -H "Accept: application/vnd.github.raw" \
  https://api.github.com/repos/sirxsniper/kyro-harness/contents/install.sh | sh
```

Open a new terminal, then run `kyro version` and `kyro doctor`.

Optional extras: `ripgrep` for faster search, Chromium or Chrome for screenshots, and `secret-tool` (package `libsecret-tools`) so API keys are kept in the system key store. Without it, keys you type into Kyro go to `~/.kyro/keys.json`, readable only by you (environment variables work too).

## Windows

In PowerShell:

```powershell
irm -Headers @{Authorization="Bearer $(gh auth token)"; Accept="application/vnd.github.raw"} https://api.github.com/repos/sirxsniper/kyro-harness/contents/install.ps1 | iex
```

Open a new Windows Terminal tab, then run `kyro version` and `kyro doctor`.

Use Windows Terminal rather than the old console window, and install [Git for Windows](https://git-scm.com/download/win) (`winget install --id Git.Git`): Kyro then runs commands in Git Bash, and `/undo`, `/redo` and `/rewind` work (they need git). Without it, commands run in Windows PowerShell and there is no undo. Keys you type into Kyro are kept in `%USERPROFILE%\.kyro\keys.json`, readable only by your account. In Windows Terminal, alt+enter is full screen: use ctrl+j for a new line in a message.

## First run

1. Open a terminal in a project folder and type `kyro`.
2. Say yes to trusting the folder.
3. Connect your model server. Servers already running on your machine are found for you. Otherwise pick **Kyro** (your Kyro console), **A cloud provider**, **An open-source server** or **Any server by address**, then enter its address (for example `http://10.0.0.20:8080/v1`) and its key if it needs one. For Anthropic, only the key from the Anthropic Console is asked; see [anthropic.md](anthropic.md). Kyro reads the model's context window, longest reply, picture support and reasoning levels from the server.
4. Pick the mode to start in: Ask, Auto or Bypass (Shift+Tab changes it any time).

You land on the start screen with the model, its context window, the folder and the mode on top.

## Try it

A ten-minute tour of the main features. Use a project in git so you can see every change.

| Try | What you should see |
| --- | --- |
| `what does this project do?` | Kyro reads and searches the code without asking, then answers. |
| Ask for a small change | In Ask mode a prompt shows exactly what will change. Allow it, and a red and green diff appears. |
| `shift+tab`, then ask for a bug fix | Auto mode: Kyro edits, then runs the project's checks itself and ends with **✓ Checked**. |
| `esc` while it works | It stops at once. |
| `esc` `esc` | Pick an earlier message and go back to it: files, conversation, or both. |
| `/undo` | The last turn's files come back. |
| `@` and part of a file name | The file is attached to your message. |
| `!git status` | You run a command yourself, and Kyro sees the output. |
| `search the web for the latest Go release` | Kyro searches the web and reads the pages. No key needed. |
| `/plan` and an idea | Kyro finds out what it needs, asks you what only you decide, and writes a plan. Approve it, then build it with a workflow (build, review, critique, fix, final checks), build it now, or keep it for `/build` later. |
| `/settings` | Every setting, changed right there. |
| `/model`, `/effort`, `/context` | Switch the model, set the reasoning level, see what fills the context. |
| Quit, then `kyro --continue` | The last session comes back with its conversation on screen. |
| `kyro -p "list the TODO comments" --output json` | One task without the screen, as JSON. |

The status bar shows the live writing speed while Kyro answers, then the prefill speed, context used, prompt cache, reasoning level, MCP servers, skills, memory, subagents and the git branch.

## Update

```sh
kyro update
```

Kyro also checks once a day and tells you when a new version is out. Set **Updates** to automatic in `/settings` to have it install new versions by itself.

## Remove

```sh
kyro uninstall
```

It asks whether to remove the program only, or everything: the program, settings, sessions, memory, undo snapshots and the keys Kyro stored. Either way it also removes the PATH line the installer added. For no questions at all:

```sh
kyro uninstall --all -y
```

### Removing by hand

For a copy too old to have `kyro uninstall --all`, or when the `kyro` command is gone but files are left:

macOS:

```sh
while security delete-generic-password -s kyro-harness >/dev/null 2>&1; do :; done
rm -rf ~/.kyro
for f in ~/.zshrc ~/.bash_profile ~/.bashrc ~/.profile; do [ -f "$f" ] && sed -i '' '/# Kyro Harness/d;/\.kyro\/bin/d' "$f"; done
```

Linux:

```sh
command -v secret-tool >/dev/null && secret-tool clear service kyro-harness
rm -rf ~/.kyro
for f in ~/.zshrc ~/.bash_profile ~/.bashrc ~/.profile; do [ -f "$f" ] && sed -i '/# Kyro Harness/d;/\.kyro\/bin/d' "$f"; done
```

Windows (PowerShell):

```powershell
Remove-Item -Recurse -Force "$HOME\.kyro"
$d = "$HOME\.kyro\bin"; $p = [Environment]::GetEnvironmentVariable("Path", "User")
[Environment]::SetEnvironmentVariable("Path", (($p -split ";") | Where-Object { $_ -and $_ -ne $d }) -join ";", "User")
```

Then open a new terminal. `which -a kyro` (or `where.exe kyro` on Windows) should print nothing.

## When something goes wrong

| What you see | What to do |
| --- | --- |
| `cannot read the latest release` | GitHub sign-in is missing: run `gh auth status`, then `gh auth login`. |
| `kyro: command not found` | Open a new terminal so the new PATH applies. |
| `cannot reach … at …` | The model server is down or the address is wrong. `/connect` shows each server and whether it answers; `/settings` → Servers and keys changes it. |
| Colours look flat | Use a terminal with full colour (see macOS above). |
| Anything else | `kyro doctor` checks the install, the servers, the tools and the keys, and says what to fix. |
