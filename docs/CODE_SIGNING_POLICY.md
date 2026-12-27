# Code signing policy

> **Status: not signed, not applied for yet.** The project is ready for free code signing of its Windows programs from the [SignPath Foundation](https://signpath.org/), but has not applied yet. Until it applies, is approved and publishes a first signed release, **every release is unsigned**, including all releases so far, and Windows SmartScreen may warn the first time you run one. This page will say when that changes.

If the project applies and is approved, its Windows releases will be signed, and this line applies to them:

> Free code signing provided by [SignPath.io](https://about.signpath.io/), certificate by [SignPath Foundation](https://signpath.org/).

Windows will then name **SignPath Foundation** as the publisher of the signed files.

## What will be signed

Only programs built from this repository's own source code, under its [MIT licence](../LICENSE), are signed.

**Kyro Desktop** (releases tagged `desktop-v<version>`, Windows x64):

| File | What it is |
| --- | --- |
| `KyroDesktop-Setup-x64.exe` | The installer. Installed, it is also the uninstaller (`Uninstall Kyro Desktop.exe`). |
| `KyroDesktop-x64.exe` | The portable app, in one file. |
| `kyro-desktop.exe` | The window, carried inside the installer. |
| `kyro-desktop-core.exe` | The session core, carried inside the installer and the portable app. |

The programs inside a download are signed before they are packed into it, so the installed and unpacked files are signed too.

**Kyro Code** (releases tagged `v<version>`): the Windows builds, `kyro-windows-amd64.exe` and `kyro-windows-arm64.exe`. The macOS and Linux builds are not part of this.

Every signed file names its product (**Kyro Desktop** or **Kyro Code**) and carries the same product version as its release tag, in its Windows version resource (the file's Properties › Details). Kyro Desktop's programs carry both, and so do Kyro Code's Windows builds from the first release after v0.1.80 (v0.1.80 and earlier carry neither, and stay unsigned).

## How a signed release is made

1. A version is tagged in this public repository, [github.com/sirxsniper/kyro-harness](https://github.com/sirxsniper/kyro-harness).
2. GitHub Actions builds the release from that tag, with the workflow checked in under [`.github/workflows/`](../.github/workflows/). A build made on anyone's own computer is never signed.
3. The unsigned files go from that workflow to SignPath, which checks that they were built by this repository's workflow.
4. Each signing request is approved by hand by an Approver (below), who checks that it comes from the release tag it claims.
5. The signed files and their `checksums.txt` are published on the release's GitHub page.

Until signing starts, releases are built with [`scripts/release.sh`](../scripts/release.sh) (Kyro Code) and [`desktop/scripts/package.ps1`](../desktop/scripts/package.ps1) (Kyro Desktop), and are unsigned. Every release has a `checksums.txt` with each file's SHA-256: in PowerShell, `Get-FileHash .\KyroDesktop-Setup-x64.exe` gives the one to compare.

## Team roles

| Role | Who | What they do |
| --- | --- | --- |
| Authors (committers) | Daniel Cojocaru ([@sirxsniper](https://github.com/sirxsniper) and [@exeo-uk](https://github.com/exeo-uk)) | Write and commit the source code. |
| Reviewers | Daniel Cojocaru ([@sirxsniper](https://github.com/sirxsniper) and [@exeo-uk](https://github.com/exeo-uk)) | Review every change from someone outside the team before it is merged. |
| Approvers | [Daniel Cojocaru (@sirxsniper)](https://github.com/sirxsniper) | Approve each signing request by hand. |

The team is one person with two GitHub accounts: @sirxsniper owns the repository, and most commits are made from @exeo-uk. Everyone who has committed to the project is listed on its [contributors page](https://github.com/sirxsniper/kyro-harness/graphs/contributors). Every account in these roles must use multi-factor authentication for GitHub and for SignPath.

## What the installers change

- **Kyro Desktop's installer** works for the current user only, with no administrator rights. It puts the app in `%LOCALAPPDATA%\Programs\Kyro Desktop`, adds a Start menu entry, a desktop shortcut if you say yes, "Open in Kyro Desktop" on folders in Explorer, the `kyro-desktop` entry for Win+R, and its uninstall entry in Settings › Apps, all under `HKEY_CURRENT_USER`. Its first box lists these changes before it makes any, says that the app checks GitHub for a newer version every two hours, links the [privacy policy](PRIVACY.md), and has a **Check for updates** tick to turn that check off (`/noupdates` does the same for a silent install). Uninstalling removes all of these, and asks before it deletes your sessions and settings.
- **Kyro Code's install script** puts `kyro` in `~/.kyro/bin` and adds that folder to your `PATH`: on Windows your user `PATH`, on macOS and Linux a line in your shell's start file (and a link in a folder already on your `PATH`, when there is one you can write to). It prints each change as it makes it, and when it finishes says that Kyro Code checks GitHub for new versions, how to turn that off and where the privacy policy is. `kyro uninstall` removes them.

## Privacy

Neither program sends anything to the project. On their own, both ask GitHub whether a newer version is out, which you can turn off; everything else goes only to the model servers and services you set up or turn on. The [privacy policy](PRIVACY.md) lists every connection, what it sends, when, and how to turn it off.

## Reporting a problem

Report a signed file that misbehaves, or anything this policy does not keep to, in the project's [GitHub issues](https://github.com/sirxsniper/kyro-harness/issues). Problems with a certificate can also go to the [SignPath Foundation](https://signpath.org/).
