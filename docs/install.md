# Install, try and remove

Kyro is one program file. The installer downloads the build for your system from the latest release, checks its checksum, puts it in `~/.kyro/bin` and adds that folder to your PATH. Nothing else is installed.

## macOS

```sh
curl -fsSL https://kyro.skynest.uk/kyro-code | sh
```

Open a new terminal window, then check it:

```sh
kyro version
kyro doctor
```

Kyro looks its best in a terminal with full colour: Ghostty, iTerm2, WezTerm, Kitty or Warp. Apple's Terminal works too, with slightly flatter colours.

Optional extras: `brew install ripgrep` makes search faster on big projects, and Google Chrome (or Chromium, Edge, Brave) lets Kyro take screenshots of web pages it builds and [test them](browser.md).

## Linux

The same command as macOS:

```sh
curl -fsSL https://kyro.skynest.uk/kyro-code | sh
```

Open a new terminal, then run `kyro version` and `kyro doctor`.

Optional extras: `ripgrep` for faster search, Chromium or Chrome for screenshots and [testing pages](browser.md), and `secret-tool` (package `libsecret-tools`) so API keys are kept in the system key store. Without it, keys you type into Kyro go to `~/.kyro/keys.json`, readable only by you (environment variables work too).

## Windows

In PowerShell:

```powershell
irm https://kyro.skynest.uk/kyro-code | iex
```

Open a new Windows Terminal tab, then run `kyro version` and `kyro doctor`.

Use Windows Terminal rather than the old console window, and install [Git for Windows](https://git-scm.com/download/win) (`winget install --id Git.Git`): Kyro then runs commands in Git Bash, and `/undo`, `/redo` and `/rewind` work (they need git). Without it, commands run in Windows PowerShell and there is no undo. Keys you type into Kyro are kept in Windows Credential Manager ([more](#keys-on-windows)). In Windows Terminal, alt+enter is full screen: use ctrl+j for a new line in a message.

### Keys on Windows

Keys are kept in Windows Credential Manager, as entries named `kyro-harness:<server>` (Control Panel → Credential Manager → Windows Credentials → Generic Credentials). `kyro doctor` says where they are.

- Keys that Kyro Code up to v0.1.73 kept in `%USERPROFILE%\.kyro\keys.json` move over the first time a newer version starts with no such older one still running. Each is stored, read back and only then taken out of the file.
- **An older Kyro Code cannot see moved keys**: v0.1.73 and before read only `keys.json`. After going back to one, type the key again (`/settings` → Servers and keys), or set the server's environment variable. Signing in with a Kyro account is not touched.
- `keys.json`, readable only by your account, stays in use for a key the store refuses (it takes up to 2,560 bytes), for a Kyro folder set with `KYRO_HOME`, and in a session signed in over SSH with a key, where Windows keeps the store shut: keys in the store cannot be read there, so use an environment variable or a key typed in that session.
- Deleting a server or its key in Kyro, and `kyro uninstall --all`, remove them from both places.

## Straight from GitHub

The lines above run this repository's own installer, which kyro.skynest.uk passes on. If it does not answer, run the installer from GitHub:

```sh
curl -fsSL https://raw.githubusercontent.com/sirxsniper/kyro-harness/main/install.sh | sh
```

```powershell
irm https://raw.githubusercontent.com/sirxsniper/kyro-harness/main/install.ps1 | iex
```

## Pasting a screenshot

Take the screenshot as usual (Win+Shift+S on Windows, Cmd+Ctrl+Shift+4 on a Mac), then paste it into the message:

- **Windows Terminal:** press `alt+v`. Windows Terminal keeps `ctrl+v` for its own paste and sends Kyro nothing when the clipboard holds only a picture.
- **Elsewhere:** press `ctrl+v`. In a terminal that passes `ctrl+v` on to Kyro, `alt+v` on Windows works the same way.

The picture is saved and attached at the cursor. When the clipboard holds no picture, the same keys paste its text at the cursor instead; with neither, one line says so. On Linux, a picture needs `wl-paste` (Wayland) or `xclip`; text works with those or `xsel`.

Over SSH, Kyro reads the clipboard of the machine it runs on, not the one of the computer in front of you, so a screenshot cannot be pasted there. Either run Kyro on your own computer (on Windows, in Windows Terminal), or save the screenshot as a file on the machine Kyro runs on (copy it there with `scp`, for example) and give Kyro its path: type `@` and the path, or put the path in your message. Text you paste with the terminal's own paste works over SSH as anywhere else.

## First run

1. Open a terminal in a project folder and type `kyro`.
2. Say yes to trusting the folder.
3. Connect your model server. Servers already running on your machine are found for you. Otherwise pick **Kyro** (your Kyro console, whose address `https://kyro.skynest.uk/v1` is filled in for you to keep or change), **A cloud provider**, **An open-source server** or **Any server by address**, then enter its address (for example `http://10.0.0.20:8080/v1`) and its key if it needs one. For Anthropic, only the key from the Anthropic Console is asked; see [anthropic.md](anthropic.md). Kyro reads the model's context window, longest reply, picture support and reasoning levels from the server.
4. Pick the mode to start in: Ask or Auto. Bypass is for one session at a time: Shift+Tab or `kyro --mode bypass`.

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
| `/plan` and an idea | Kyro finds out what it needs, asks you what only you decide, and writes a plan. Approve it, then build it with a workflow (build, critique, review, fix, final checks), build it now, or keep it for `/build` later. |
| `/settings` | Every setting, changed right there. |
| `/model`, `/effort`, `/context` | Switch the model, set the reasoning level, see what fills the context. |
| Quit, then `kyro --continue` | The last session comes back with its conversation on screen. |
| `kyro -p "list the TODO comments" --output json` | One task without the screen, as JSON. |

The status bar shows the live writing speed while Kyro answers, then the prefill speed, context used, prompt cache, reasoning level, MCP servers, skills, memory, subagents and the git branch.

## Update

```sh
kyro update
```

Kyro also checks for a new version at start, when it last looked over an hour ago, and every 2 hours while it runs. Every Kyro on the computer shares what the last one found (`~/.kyro/update.json`), so GitHub is asked at most once every 2 hours, with a short timeout and no retry; offline, or when GitHub says its rate limit is reached, Kyro waits for the next interval, or for the time GitHub gives. A new version shows as a chip in the status bar (`v0.1.67 available`) and a line, once a session. Set **Updates** to **Install automatically** in `/settings` to have it downloaded, checked against the release's checksums and installed in the background (one Kyro installs it, once): the chip then says `restart to use v0.1.67`, and the Kyro you run keeps running until you restart it. **Off** never checks.

The checks, and the install when Updates is automatic, send no GitHub token. `kyro update`, which you run, sends one when there is one (`KYRO_GITHUB_TOKEN`, `GITHUB_TOKEN`, `GH_TOKEN` or the GitHub CLI's sign-in), only so GitHub's rate limit counts your account instead of your address. The [privacy policy](PRIVACY.md) lists what each request sends.

### Going back a version

```sh
kyro update --previous
kyro update v0.1.72
```

`--previous` puts back the version from before the last update. Each update keeps that one program beside the new one (`~/.kyro/bin/kyro.prev-v0.1.73`), so nothing is downloaded, and running it again returns you to the version you left. Kyro keeps that copy from v0.1.74 on: after an update from an older one, name the version instead. `kyro update v0.1.72` downloads that release and checks it against its checksums, as any update.

Both **hold** the version: no chip, no line and no automatic update until you run a plain `kyro update`, which installs the newest version and ends the hold. `kyro version`, `kyro doctor` and `/settings` say when a version is held, and `kyro doctor` names the one kept.

Versions up to v0.1.73 know less, and Kyro says so when you go back to one:

- They know no held version. **Updates** is set to **Off** while you are on one, and comes back with the next newer version. Their own `kyro update` takes no version: it installs the newest.
- They drop settings they do not know when they save. Your `settings.json` is copied first, to `~/.kyro/settings-before-v0.1.72.json`. Later versions keep settings they do not know.
- On Windows they read keys only from `~/.kyro/keys.json`, not from Windows Credential Manager. Type a key again there, or set the server's environment variable.

## Remove

```sh
kyro uninstall
```

It asks whether to remove the program only, or everything: the program, settings, sessions, memory, undo snapshots and the keys Kyro stored. Either way it also removes the PATH line the installer added, and the link it made so `kyro` worked in the terminal you installed from. For no questions at all:

```sh
kyro uninstall --all -y
```

### Removing by hand

For a copy too old to have `kyro uninstall --all`, or when the `kyro` command is gone but files are left:

macOS:

```sh
while security delete-generic-password -s kyro-harness >/dev/null 2>&1; do :; done
rm -rf ~/.kyro
for f in ~/.zshrc ~/.bash_profile ~/.bashrc ~/.profile; do [ -f "$f" ] && sed -i '' '/# Kyro Code/d;/# Kyro Harness/d;/\.kyro\/bin/d' "$f"; done
for d in ~/.local/bin ~/bin /usr/local/bin /opt/homebrew/bin; do [ "$(readlink "$d/kyro" 2>/dev/null)" = "$HOME/.kyro/bin/kyro" ] && rm -f "$d/kyro"; done
```

Linux:

```sh
command -v secret-tool >/dev/null && secret-tool clear service kyro-harness
rm -rf ~/.kyro
for f in ~/.zshrc ~/.bash_profile ~/.bashrc ~/.profile; do [ -f "$f" ] && sed -i '/# Kyro Code/d;/# Kyro Harness/d;/\.kyro\/bin/d' "$f"; done
for d in ~/.local/bin ~/bin /usr/local/bin /opt/homebrew/bin; do [ "$(readlink "$d/kyro" 2>/dev/null)" = "$HOME/.kyro/bin/kyro" ] && rm -f "$d/kyro"; done
```

Windows (PowerShell):

```powershell
cmdkey /list | Select-String "kyro-harness:\S.*" | ForEach-Object { cmdkey "/delete:$($_.Matches[0].Value.Trim())" }
Remove-Item -Recurse -Force "$HOME\.kyro"
$d = "$HOME\.kyro\bin"; $p = [Environment]::GetEnvironmentVariable("Path", "User")
[Environment]::SetEnvironmentVariable("Path", (($p -split ";") | Where-Object { $_ -and $_ -ne $d }) -join ";", "User")
```

Then open a new terminal. `which -a kyro` (or `where.exe kyro` on Windows) should print nothing.

## When something goes wrong

| What you see | What to do |
| --- | --- |
| `cannot read the latest release` | GitHub could not be reached, or it limits how often one address can ask: try again in a minute, or set `KYRO_GITHUB_TOKEN` to a GitHub token. |
| `kyro: command not found` | Open a new terminal so the new PATH applies. |
| `cannot reach … at …` | The model server is down or the address is wrong. `/connect` shows each server and whether it answers; `/settings` → Servers and keys changes it. |
| Colours look flat | Use a terminal with full colour (see macOS above). |
| Anything else | `kyro doctor` checks the install, the servers, the tools and the keys, and says what to fix. |
