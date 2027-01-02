# Kyro Desktop and Kyro Code on a Mac

Both run on a Mac without an Apple Developer account. They are signed ad
hoc (`codesign -s -`): a signature that names no developer, needs no
certificate and is never notarised. It does not expire, and nothing has
to be signed again after 7 days or a year. macOS asks once, the first time
a copy downloaded by a browser is opened; a copy `gh` or `curl`
downloaded is opened as any app.

## Getting them

`.github/workflows/macos-build.yml` builds both on a GitHub-hosted Mac
(`macos-26`, Xcode 26.6 when the image has it). It runs when started by
hand, and on a push that changes how the Mac builds are made (the
workflow, `desktop/macos/**`, `desktop/scripts/package-macos.sh`). Nothing
is published: each run keeps two artifacts. `checks.yml`'s macOS job vets
Kyro Desktop's Mac code and runs its Mac tests on every push.

| Artifact | In it |
| --- | --- |
| `KyroDesktop-macos` | `KyroDesktop-macos-universal.zip` ("Kyro Desktop.app", for Apple silicon and Intel Macs; `-arm64` if the Intel build failed, which the run's summary says), `checksums.txt`, `first-start.png` (the window on the runner, when it could take one) |
| `kyro-code-macos` | `kyro-code-macos-<version>.zip`: `kyro-darwin-arm64`, `kyro-darwin-amd64` and their `checksums.txt` |

Start a build (`--ref` names the branch or tag whose workflow and source
are built):

```sh
gh workflow run macos-build.yml -R sirxsniper/kyro-harness --ref main
gh workflow run macos-build.yml -R sirxsniper/kyro-harness --ref main -f version=0.1.4 -f code_version=v0.1.82
gh run list -R sirxsniper/kyro-harness --workflow macos-build.yml --limit 3
```

`version` is Kyro Desktop's (empty: a `desktop-v<version>` tag's, else the
frontend's `package.json` version with `-dev`), `code_version` Kyro Code's
(empty: a `v*` tag's, else the source's own). `-f ref=<tag or commit>`
builds another source with this workflow: Kyro Code from any, Kyro Desktop
from ee69b3fa on (the Mac build's first commit; an older one stops at once
and says so).

GitHub keeps a run's artifacts for 90 days (the repository's setting):
keep the zip, not the link. The repository is public, so anyone signed in
to GitHub can download a run's artifacts until then. They hold the builds
of the public source, their checksums and `first-start.png` (the window's
first screen with a throwaway home), nothing of yours.

## Kyro Desktop

### Install

On the Mac, with `gh` signed in:

```sh
cd ~/Downloads
gh run download <run id> -R sirxsniper/kyro-harness -n KyroDesktop-macos
shasum -a 256 -c checksums.txt
ditto -x -k KyroDesktop-macos-*.zip /Applications
open "/Applications/Kyro Desktop.app"
```

Files `gh` downloads carry no quarantine, so the app opens at once.

A newer build goes in place of the old one, never over it: `ditto` would
merge the two bundles (a file the new one no longer has stays, and the
signature no longer matches), and a signed program written over in place
can be stopped at its next start. Quit Kyro Desktop first (its sessions and
settings are in its home, not in the app), then:

```sh
rm -rf "/Applications/Kyro Desktop.app"
ditto -x -k KyroDesktop-macos-*.zip /Applications
```

From a browser (the run's page on GitHub, Artifacts), the zip is marked as
downloaded from the internet and macOS stops the app the first time:
"Apple could not verify 'Kyro Desktop' is free of malware". Either

- unzip it, move "Kyro Desktop.app" to Applications, and take the mark
  off in Terminal:

  ```sh
  xattr -dr com.apple.quarantine "/Applications/Kyro Desktop.app"
  ```

- or open it once (Done), then System Settings › Privacy & Security, under
  Security: "Kyro Desktop" was blocked … **Open Anyway**, and your password.
  Since macOS 15 this is the only way from the Finder: Control-click › Open
  no longer opens an app that is not notarised.

After that it opens as any app, for good.

### What it needs

- macOS 13 or later, with Safari 17 or later (the window is the system's
  WebKit). The menus are placed with CSS anchor positioning, which WebKit
  has from Safari 26 (macOS 14 and later, updated); before that they open in
  the middle of the window.
- Apple silicon or Intel (the universal build).

### Where its things are

- Its home: `~/Library/Application Support/Kyro Desktop` (settings,
  sessions, memory, logs under `logs/desktop`), as `%APPDATA%\Kyro Desktop`
  on Windows. `KYRO_DESKTOP_HOME` puts it elsewhere.
- Sign-ins and keys: the macOS Keychain (Keychain Access, items of the
  service `kyro-desktop`).
- The app: `Contents/MacOS/kyro-desktop` is the window,
  `kyro-desktop-core` beside it each session's core.

### How it differs from Windows

- The window keeps the Mac's traffic lights over its own title bar. The
  menu bar has the app menu (About, Hide, Quit), Edit and Window: no
  Reload, so no key takes the app's page away.
- Keys: Cmd works for every key the app lists with Ctrl, and keycaps show
  ⌘, ⌥, ⇧ and ⌃. The Control key is its own (⌃ in Settings › Keyboard):
  in the message box Control A, E, K, D, H and the rest move and delete as
  in every Mac text field, and a key recorded with Cmd or Control is the
  key that works. macOS keeps Cmd H (Hide), Cmd Option H (Hide Others) and
  Cmd M (Minimise): Sessions, Ctrl H on Windows, is in the sidebar, or give
  it other keys in Settings › Keyboard. Option keys such as Ctrl Alt B
  (the right panel) work although Option changes the letter it types.
- Quit Kyro Desktop (Cmd Q, the Dock) asks while a session works, as the
  last window's close does (Settings › Behaviour › Closing while Kyro
  works). With none working, or Closing on Stop, it quits at once, and
  never holds up a logout, restart or shutdown.
- Started from the Finder or the Dock, the app takes the PATH your login
  shell sets up (Homebrew, `~/.local/bin`, …), so the sessions find the
  same tools as in a terminal. The window waits 3 seconds for it at most;
  a slower profile (nvm, conda) has 10 seconds, and its PATH is then every
  session's started after it. `logs/desktop/desktop.log` says which PATH
  the sessions got ("the login shell's PATH (…)", or a warning that it gave
  none, with the usual folders instead: start the app from a terminal to
  give it that terminal's PATH). The app calls macOS's own `security` and
  `open` by their paths, never a program of the same name on that PATH.
- The attach menu's Capture part of the screen is macOS's own (Cmd Shift
  4's): drag a part, or Space and a click for a window, Esc for none.
  macOS asks once for Screen Recording for Kyro Desktop (System Settings ›
  Privacy & Security); until it is allowed, a capture shows only the
  desktop. Paste from the clipboard takes the picture copied last.
- Write in your editor (Ctrl G) opens TextEdit on its own: save (Cmd S) and
  quit it (Cmd Q), and the text comes back. `$VISUAL` or `$EDITOR`, when
  set, go first, as in a terminal.
- While sessions work in the background, the menu bar shows the K in the
  menu bar's own colour; its menu has Show Kyro Desktop and Quit.
- Files the Finder would run, install or follow (`.command`, `.pkg`,
  `.mobileconfig`, `.webloc`, an app …) are shown in the Finder, never
  opened.
- Notifications: macOS asks once whether Kyro Desktop may show them
  (with Settings › Alerts › Notifications on Never it does not ask); the
  taskbar's progress is Windows' only.
- It does not update itself: install a newer build in place of it (see
  Install). Each build is a new ad hoc signature, so macOS may ask again
  for a folder it asked about before (Desktop, Documents, Downloads), and
  for Screen Recording.
- The window's light or dark title bar follows the theme chosen in
  Settings from the next start, as on Windows.
- No installer and no portable build: the app is the bundle.

### Remove it

Quit it, delete "Kyro Desktop.app", and, to remove its sessions and
settings too, `~/Library/Application Support/Kyro Desktop` and its Keychain
items (`kyro-desktop`).

## Kyro Code

Kyro Code's releases carry `kyro-darwin-arm64` and `kyro-darwin-amd64`;
the install script picks the right one and puts it on the PATH:

```sh
curl -fsSL https://kyro.skynest.uk/kyro-code | sh
```

(docs/install.md). A build from the workflow instead:

```sh
gh run download <run id> -R sirxsniper/kyro-harness -n kyro-code-macos
ditto -x -k kyro-code-macos-*.zip .
mkdir -p ~/.kyro/bin    # where the install script puts it, on the PATH it sets up
install -m 755 kyro-code-macos-*/kyro-darwin-$(uname -m | sed 's/x86_64/amd64/') ~/.kyro/bin/kyro
~/.kyro/bin/kyro --version
```

## Building on a Mac

With Go (`desktop/go.mod`'s), Node 22 or later and Xcode's command line
tools (`xcode-select --install`):

```sh
desktop/scripts/package-macos.sh                 # Apple silicon, 0.1.4-dev
desktop/scripts/package-macos.sh -a universal -v 0.1.4 -o ~/kd
```

It builds the frontend, the window (cgo, for macOS 13 and later), the core
(`cmd/kyro -tags desktop`, CGO off), puts "Kyro Desktop.app" together
(`desktop/macos/Info.plist`, the icon from `desktop/macos/appicon.png`),
signs it ad hoc, checks the signature and zips it with `ditto`. The script
says `-h` for the rest.

The macOS job also runs the frontend's tests and the Mac's own Go tests
(`go test -run 'Mac|Darwin|LoginPath' ./internal/ui` in `desktop/`, with
`KYRO_TEST_CLIPBOARD=1`, as the clipboard test writes the clipboard), and
starts the app three times: Apple silicon's and Intel's (under Rosetta)
with a throwaway home, then as the Finder does (`open`, the runner's own
home), where the login shell's PATH has to be in `desktop.log`. Each time
its page has to load and reach the app, and the app to keep running. The
Windows builds (`desktop-release.yml`, `kyro-code-release.yml`) do not
change.
