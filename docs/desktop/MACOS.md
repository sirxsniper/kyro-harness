# Kyro Desktop and Kyro Code on a Mac

Both run on a Mac without an Apple Developer account. They are signed ad
hoc (`codesign -s -`): a signature that names no developer, needs no
certificate and is never notarised. It does not expire, and nothing has
to be signed again after 7 days or a year. macOS asks once, the first time
a copy downloaded by a browser is opened; a copy `gh` or `curl`
downloaded is opened as any app.

## Getting them

`.github/workflows/macos-build.yml` builds both on a GitHub-hosted Mac. It
runs when started by hand, and on a push that changes how the Mac builds
are made (the workflow, `desktop/macos/**`, `desktop/scripts/package-macos.sh`).
Nothing is published: each run keeps two artifacts.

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
(empty: a `v*` tag's, else the source's own).

GitHub keeps a run's artifacts for 90 days (the repository's setting):
keep the zip, not the link.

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

- The window keeps the Mac's traffic lights over its own title bar; Cmd
  works for every key the app lists with Ctrl (the page has the keys
  before the Mac's menus: Cmd C, V, X and A that it leaves go to the Edit
  menu), and keycaps show ⌘, ⌥, ⇧.
- Quit Kyro Desktop (Cmd Q, the Dock) asks while a session works, as the
  last window's close does (Settings › Behaviour › Closing while Kyro
  works).
- Started from the Finder or the Dock, the app takes the PATH your login
  shell sets up (Homebrew, `~/.local/bin`, …), so the sessions find the
  same tools as in a terminal.
- Notifications: macOS asks once whether Kyro Desktop may show them
  (with Settings › Alerts › Notifications on Never it does not ask); the
  taskbar's progress is Windows' only.
- It does not update itself: install a newer build over it (quit it
  first). Each build is a new ad hoc signature, so macOS may ask again
  for a folder it asked about before (Desktop, Documents, Downloads).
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
(`go test -run 'Mac|Darwin|LoginPath' ./internal/ui` in `desktop/`), and
starts the app with a throwaway home: its page has to load and reach the
app, and the app to keep running. The Windows builds
(`desktop-release.yml`, `kyro-code-release.yml`) do not change.
