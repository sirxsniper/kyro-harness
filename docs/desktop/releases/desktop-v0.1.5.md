Kyro Desktop 0.1.5 runs on a Mac, for Apple silicon and Intel, with the Mac's own menu bar, keys, Quit, screen capture and editor; web search is free and needs no key, through your Kyro console's own search first; and MCP tools are found by any of your words.

## Kyro Desktop on a Mac

- **The first Mac build**: "Kyro Desktop.app" for Apple silicon and Intel Macs in one (`KyroDesktop-macos-universal.zip`), for macOS 13 or later. It is signed ad hoc: no Apple Developer account, not notarised, and nothing that expires or has to be signed again. How to open it the first time is under How to install.
- **The window** keeps the Mac's traffic lights over its own title bar, with room left for them (none in full screen). The light or dark title bar follows the theme chosen in Settings from the next start, as on Windows.
- **The menu bar** has the app menu (About, Hide, Hide Others, Show All, Quit), Edit and Window. There is no Reload, so no key takes the app's page away.
- **Keys**: Cmd works for every key the app lists with Ctrl, and keycaps show ⌘, ⌥, ⇧ and ⌃ as the Mac's menus do (⇧⌘P). The Control key is its own (⌃ in Settings › Keyboard): in the message box Control A, E, K, D, H and the rest move and delete as in every Mac text field. A key recorded with Cmd or Control is the key that works, and Option keys such as Ctrl Alt B (the right panel, ⌥⌘B) work although Option changes the letter it types. Cmd H (Hide), Cmd Option H (Hide Others) and Cmd M (Minimise) stay macOS's, and Settings › Keyboard says so when you try to record one. Sessions, Ctrl H on Windows, is in the sidebar, or give it other keys.
- **Quit** (Cmd Q, the Dock's Quit, logging out) asks while a session works, as closing the last window does (Settings › Behaviour › Closing while Kyro works). With none working, or Closing on Stop, it quits at once, and it never holds up a logout, a restart or a shutdown.
- A click on the Dock's icon brings back a window that was in the background or minimised. While sessions work in the background, the menu bar shows the K in the menu bar's own colour; its menu has Show Kyro Desktop and Quit.
- **Your tools are found**: started from the Finder or the Dock, the app takes the PATH your login shell sets up (Homebrew, `~/.local/bin` …), so the sessions find the same tools as in a terminal. The window waits 3 seconds for it at most; a slower profile (nvm, conda) has 10 seconds, and its PATH then goes to every session started after it. `logs/desktop/desktop.log` says which PATH the sessions got.
- **Capture part of the screen** is macOS's own (Cmd Shift 4's): drag over a part, or Space and a click for a window, Esc for none. macOS asks once to allow Screen Recording for Kyro Desktop (System Settings › Privacy & Security); until then a capture shows only the desktop. Paste from the clipboard takes the picture copied last.
- **Write in your editor** opens TextEdit on its own: save (⌘S) and quit it (⌘Q), and the text comes back; the message box says so while it waits. `$VISUAL` or `$EDITOR`, when set, go first. VS Code, Cursor and Zed are found inside their apps, also when their shell command was never installed. A script or a settings file opens in TextEdit, so it is never run.
- Files the Finder would run, install or follow (`.command`, `.pkg`, `.mobileconfig`, `.webloc`, an app …) are shown in the Finder, never opened.
- **Notifications** are macOS's: it asks once whether Kyro Desktop may show them (not with Settings › Alerts › Notifications on Never). Settings › Alerts says so and has no taskbar row on a Mac.
- Its home is `~/Library/Application Support/Kyro Desktop` (settings, sessions, memory, logs), and sign-ins and keys are in the macOS Keychain (the service `kyro-desktop`). macOS's own `security` and `open` are called by their paths, never a program of the same name on your PATH.
- Each build is made, tested and started on a GitHub-hosted Mac before it is kept: the frontend's tests and the Mac's own tests, then three starts (Apple silicon, Intel under Rosetta, and as the Finder starts it), each of which has to load its page and keep running.

## Free web search

- **Web search needs no key.** It asks the Kyro console you are signed in to first (its own free search, SearXNG first, which works away from your local network too), then a SearXNG you set up, then Exa with your key, else Exa's free access.
- **Settings › Models and servers** has **SearXNG address (optional)** beside the Exa key: a SearXNG with its JSON format on, asked when your Kyro console does not answer, before Exa. Searches use it within a minute; empty is none. The Exa key says it is optional, only the fallback.
- A sign-in to the Kyro console made while sessions run is used for their searches without a restart.
- The search's line in the conversation says where it was answered ("Kyro console (SearXNG)", "Kyro console (Exa fallback)", "SearXNG", "Exa", ", cached"), and when an earlier place failed the model is told which and why.
- Answers are kept for 30 minutes for news and 24 hours for the rest, so the same search again is answered at once.
- The words sent to a SearXNG lose its own syntax (a leading `!`, `?`, `:` or `<`), so a query cannot switch it to other engines.
- `web_fetch` reads the page itself first, and asks Exa only for a page the site refused, a bot check (Cloudflare, a CAPTCHA wall), a page that is not text or one it could not reach. A public PDF is read by Exa and says so; a PDF on this computer or your local network is not read and never sent to Exa.
- Pages at 100.64.0.0/10 (the addresses Tailscale gives its machines) count as your local network, so they are never named to Exa.
- The first run's import of your Kyro Code settings brings its SearXNG address too, and its Exa key box says it is optional.

## MCP tools found by their words

- When your MCP servers bring many tools, the model finds them with `mcp_search`, which now finds a tool by any of the words it searches for and puts the best first. Plurals and verb forms meet (issues and issue, creating and create), `repo` finds `repository` and `screen` finds `screenshot`, and `pr` finds pull requests. Before, every word had to be in the tool's name or description as written, so a search of several words usually found nothing.
- The list is the same whatever order the servers connected in, and the start of every request stays the same, so the server's cache is kept.

## Fixed

- A session's browser tool and screenshots work on Windows when Kyro Desktop runs as administrator, and with Edge when a Windows compatibility layer is set. Chrome and Edge started that way restart themselves at once, and every page and picture failed with "the browser ended as it started" or "no picture was written".
- desktop.log says each time a window's page has started and reached the app ("a window's page started (Kyro Desktop 0.1.5 on windows/amd64)"), so a start that shows nothing can be told from one that never loaded.

## Updating from 0.1.4

The installed 0.1.4 looks for a new version a minute after it starts and every two hours, or at once with **Check now** in Settings › Updates and about. When it finds 0.1.5, press Install and restart (with **Install on their own**, it installs when you quit). Your sessions, settings, sign-ins, memory and the desktop shortcut are kept. Kyro Code v0.1.83 has the same engine changes.

The portable app does not update itself. Download the new `KyroDesktop-x64.exe` and put it where the old one was. Its `Kyro Desktop Data` folder stays as it is.

On a Mac, Kyro Desktop does not update itself: put a newer build in place of the old one (see below).

## How to install

**Windows**

1. Open https://kyro.skynest.uk/kyro-desktop and download `KyroDesktop-Setup-x64.exe`.
2. Run it. It needs no administrator rights: it installs for you only, into `%LOCALAPPDATA%\Programs\Kyro Desktop`. Its first box lists what it adds before it changes anything, and has a **Check for updates** tick.
3. Windows SmartScreen may warn the first time, because the program is not signed: choose "More info", then "Run anyway".
4. Open Kyro Desktop. The first run helps you connect a model: sign in to the Kyro console, pick a cloud provider, enter the address of your own server, or import your Kyro Code settings (your Kyro Code folder is only read, never changed).

To remove it, use Settings › Apps › Installed apps › Kyro Desktop › Uninstall. Memory and skills added from links that Kyro Desktop shares with Kyro Code stay in Kyro Code's folder. For a silent install, run `KyroDesktop-Setup-x64.exe /S` (`/desktop` adds a desktop shortcut, `/noupdates` turns the update check off). `KyroDesktop-x64.exe` is the portable app: one file, no install, everything in a `Kyro Desktop Data` folder beside it.

**Mac**

1. Download `KyroDesktop-macos-universal.zip` from this release's files. With `gh` signed in, nothing more is needed to open it afterwards:

   ```sh
   cd ~/Downloads
   gh release download desktop-v0.1.5 -R sirxsniper/kyro-harness -p 'KyroDesktop-macos-*.zip'
   ditto -x -k KyroDesktop-macos-universal.zip /Applications
   open "/Applications/Kyro Desktop.app"
   ```

2. A copy a browser downloaded is marked as from the internet, and macOS stops it the first time ("Apple could not verify 'Kyro Desktop' is free of malware"), because it is not notarised. Unzip it, move "Kyro Desktop.app" to Applications, and either take the mark off in Terminal, `xattr -dr com.apple.quarantine "/Applications/Kyro Desktop.app"`, or open it once (Done), then System Settings › Privacy & Security › **Open Anyway**, and your password. Since macOS 15 Control-click › Open no longer opens an app that is not notarised. After that it opens as any app.
3. A newer build goes in place of the old one, never over it: quit Kyro Desktop (its sessions and settings are kept in its home, not in the app), `rm -rf "/Applications/Kyro Desktop.app"`, and unzip the new one.

To remove it, quit it and delete "Kyro Desktop.app"; to remove its sessions and settings too, also `~/Library/Application Support/Kyro Desktop` and its Keychain items (`kyro-desktop`). docs/desktop/MACOS.md in the repository says more.

## Checking your download

`checksums.txt` lists the SHA-256 of every file. In PowerShell: `Get-FileHash .\KyroDesktop-Setup-x64.exe`. On a Mac: `shasum -a 256 KyroDesktop-macos-universal.zip`.

## Known limits

- Windows 10 and 11 on x64, and macOS 13 or later on Apple silicon and Intel. Linux comes later.
- On Windows it needs the Microsoft Edge WebView2 Runtime. Windows 11 always has it; on Windows 10 the installer tells you if it is missing. On a Mac it uses the system's WebKit (Safari 17 or later); its menus are placed as Safari 26 places them (macOS 14 and later, updated), and before that they open in the middle of the window.
- The programs are not signed on Windows, so SmartScreen warns on the first run. On a Mac they are signed ad hoc and not notarised, so a copy a browser downloaded is stopped the first time (see How to install).
- On a Mac there is no installer, no portable app and no update check: install a newer build in place of the old one. Each build has a new ad hoc signature, so macOS may ask again for a folder it asked about before (Desktop, Documents, Downloads) and for Screen Recording.
- Scrolling up through turns not yet drawn can still move what you read by a few pixels as each one is drawn (at most 15 px a turn in our long test chat).
- At the smallest window size (880×560), the right drawer covers Send. It lies over the conversation by design, and Esc closes it.
- The first run's import of Kyro Code settings that include a Kyro server can stop at "Kyro has no model yet", and its Connect a server then asks to name a server that already exists.
- A full-page picture holds at most 5,000 px of the page, and says so for a longer one.
- Kyro fetches a link again for each answer you give, so a large repository takes a moment between the questions.
- Turning Share with Kyro Code on or off applies to the sessions opened from then on.
- Kyro Cloud: pictures up to 4 megapixels (2048×2048), a larger one is scaled down; stickers and video animations are not included; a song waits its turn on the console's shared queue. Songs and animations play only in Kyro Desktop's window, not on the console's page.
- Memory and CPU use were not measured again for this release, whose changes on Windows are web search and two rows in Settings. 0.1.4 used about 310 to 317 MB with one idle session and under 1.5 % of one core idle.
- When several cards wait at once, the one shown does not yet say "1 more waiting".
- A model server that refuses every request that offers tools gets an error on each turn; Kyro does not yet try again without tools.
- The Anthropic API is used directly only at api.anthropic.com; any other address is spoken to as an OpenAI-compatible server.
