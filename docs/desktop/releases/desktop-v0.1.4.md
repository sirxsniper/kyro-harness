Kyro Desktop 0.1.4 gives every pane a scrollbar you can see and grab, and fast ways through a long conversation; New session in a project starts a chat again, and adding a connection in Settings works while the session on screen has ended.

## Scrolling a long conversation

- **Every pane shows its scrollbar**, the conversation, the right panel, Settings, Help and the palette. Before, the bar was drawn only on hover, and the window never painted it, so there was none to grab. It is drawn at rest now, in every theme, light and dark: a bar at least 40 px long in a wider track, brighter and wider under the pointer and while you drag it. Dragging it to the top goes to the conversation's real start, every turn.
- **Jump buttons** at the conversation's bottom right, beside the scrollbar, in a chat longer than three screens while the pointer is over it or you have scrolled away from the end: the start, your previous and next message, and the latest. Nothing shows while a reply is followed.
- **The keys work from the message box**, where they nearly always are, as well as from the conversation:
  - Page Up and Page Down move most of a screen (from the box, from its first and last line).
  - Ctrl Home goes to the start and Ctrl End to the latest. From the box this works with an empty box, or with the caret already at the start or end of your draft, so the draft keeps its own keys.
  - Ctrl ↑ and Ctrl ↓ bring your previous and next message to the top of the view.
  - In the conversation itself, Home and End do the same as Ctrl Home and Ctrl End.
- Older turns load as you near the top, and what you are reading stays where it is. Before, "Show N earlier turns" jumped the view by thousands of pixels.
- The scrollbar shows where you are and how long the conversation is: turns not yet drawn are estimated from what they hold, where each was counted as 480 px. A tool-heavy chat of 43,923 px had read as 24,913 px.
- A message sent while you are scrolled up brings the view to the end, where your message and its reply are.
- After you pick a chat in the rail, the keys work at once: the message box takes the focus.
- The Sessions view's "Your messages" list scrolls to a long conversation's last message. Before, it was cut off, so its last messages could not be rewound or forked.

## New session in a project

- **New session in a project starts a chat.** Before, a closed session could come back in the project as "New session · ended", with its saved conversation missing from the rail and a message box that took nothing. This happened every time a session was closed while a background job ran (such as a page's `python -m http.server`), and about one close in twelve otherwise. A closed session now leaves the rail, and its saved conversation is listed under the project.
- **An ended session's row opens it again**, with its conversation. A session that ended while idle opens with a click and takes your next message. One that crashed first shows why, with **Open it again**.
- **Open it again** takes the ended row's place and opens that session's own conversation. Before, it opened another row beside it, and sometimes the project's newest conversation, which could be another chat's. A double-click opens it once. A session that ended before its first message opens a new conversation in its folder (it failed with "exit status 1").
- An ended row's ⋯ menu has **Open it again** and **Remove from the list**. It had offered Rename, Fork and Export, which need a running session.
- An ended session's message box says "This session has ended · Open it again to go on" and is dimmed, so it no longer looks as if it sends. The crash toast goes once the session is opened again.

## Adding a connection

- **Settings › Models and servers has Add a server while the session on screen has ended.** Before, it said "This session has ended…" with no way to add a server, even while other sessions of the project ran. Settings now uses another running session of the same project, and when none runs it offers **Start a session in <project>**, which starts one and leaves Settings open.
- Settings never works through another project's session: its "this project" rows (instructions, memory, safety, a shared MCP server) always read and write the project on screen.
- One Esc in a box Settings opened (Connect a model server, Add a server) closes that box and leaves Settings open. With a form half filled, the first Esc keeps what you typed and says so, and a second Esc closes Settings.
- After a Kyro Cloud sign-in or sign-out, a Kyro server's row says the same as the Kyro Cloud card. Before, it lagged one step behind ("no key" after a sign-in).

## Conversations opened again

- **On start, Reopen goes on with the conversation you left in the project.** Before, every start opened a new empty conversation.
- A reopened conversation shows Kyro's replies as formatted text (headings, lists, tables, code with Copy) and your messages with their line breaks. Before, they showed as raw Markdown on one line, and "1 turns" now reads "1 turn".
- A reopened conversation says which background jobs stopped when Kyro closed it: "Its background job stopped when Kyro closed: python -m http.server 8579. What it served is down until it is started again." The model is told to start them again before it says the page runs. Jobs left running (a session stopped from outside) are not named.

## Fixed

- **Rewind to here and Fork from here** on a message start on that message, also when an older message has the same words ("continue", "fix it"). Before, they opened the general list, and the list could choose the newer one.
- A rename from the session's header is sent once, and Esc keeps the old name. F2 renames from the message box too.
- A right-click on a rail row, a project's row or the session's title opens its ⋯ menu.
- Ctrl K finds the window's own settings too (theme, light or dark, text size, density, motion, keyboard shortcuts) and opens their section.
- The status bar's model: Options and the model list close once a model is picked, or with one Esc.
- A toast no longer covers the newest reply's Copy when the right panel is open.
- In a narrow window (remote control on a phone), the header's branch name no longer runs over Undo and Redo.
- **The browser tool** scrolls the way and as far as the model asks, and to `#id`. Before, every scroll went down. Every page and file now comes from the server again, so a script the model fixed is never run from an old cached copy. A picture of what is in view says which part of the page it shows, where it said "top 800" wherever the page was scrolled. A full-page picture scrolls through the page first, so sections that appear only once scrolled to are in it, not blank.
- A picture the model took itself counts as proof of the page only when it can be seen. A very tall full-page picture, such as 1280×16876, is shown to the model shrunk to 151×2000, and it now says so and asks for at most 5,000 px at a time.
- **A project's `.kyro` folder**: only what Kyro reads there (its settings, `KYRO.md`, skills, plugins, commands, agents, guides, bench, uploads) is Kyro's own. A model's scratch scripts and pictures there are the project's: no question for each one in Bypass and Auto, and they can be deleted. An instruction file or a git hook there still asks, as anywhere in the project.
- **Compact when idle** stays quiet when your model is not loaded or the server does not answer, and tries again after the next wait. Before, it showed a red error and sent an alert for work nobody had asked for. Nothing loads a model.
- **Installing an ssh key on another machine is asked every time, in every mode, Bypass included:** `ssh-copy-id`, a line that writes that machine's `authorized_keys`, or a copy onto it. For example: "Let the ssh key ~/.ssh/id_ed25519.pub log in to root@192.0.2.4 without a password from now on?" Given a server's password, the model still sets up key login, but this step now asks first.
- After a no to installing skills, the model's reply no longer says it installed them.
- The sessions row's file count includes what the turn's commands changed, not only the model's edits. One turn of 33 files had said 15.
- `verify` keeps what the project's own program wrote when a check only fetches a page from the model's own file server (`python -m http.server`). Before, it put one data file back and left its twin new.
- desktop.log names each problem of the first run's import ("import: 5 copied, 1 problem: kyro: sign in to it again …"). Before, it said only "1 problems".

## Updating from 0.1.3

The installed 0.1.3 looks for a new version a minute after it starts and every two hours, or at once with **Check now** in Settings › Updates and about. When it finds 0.1.4, press Install and restart (with **Install on their own**, it installs when you quit). Your sessions, settings, sign-ins, memory and the desktop shortcut are kept. Kyro Code v0.1.82 has the same engine fixes.

The portable app does not update itself. Download the new `KyroDesktop-x64.exe` and put it where the old one was. Its `Kyro Desktop Data` folder stays as it is.

## How to install

1. Open https://kyro.skynest.uk/kyro-desktop and download `KyroDesktop-Setup-x64.exe`.
2. Run it. It needs no administrator rights: it installs for you only, into `%LOCALAPPDATA%\Programs\Kyro Desktop`. Its first box lists what it adds before it changes anything, and has a **Check for updates** tick.
3. Windows SmartScreen may warn the first time, because the program is not signed: choose "More info", then "Run anyway".
4. Open Kyro Desktop. The first run helps you connect a model: sign in to the Kyro console, pick a cloud provider, enter the address of your own server, or import your Kyro Code settings (your Kyro Code folder is only read, never changed).

To remove it, use Settings › Apps › Installed apps › Kyro Desktop › Uninstall. Memory and skills added from links that Kyro Desktop shares with Kyro Code stay in Kyro Code's folder. For a silent install, run `KyroDesktop-Setup-x64.exe /S` (`/desktop` adds a desktop shortcut, `/noupdates` turns the update check off). `KyroDesktop-x64.exe` is the portable app: one file, no install, everything in a `Kyro Desktop Data` folder beside it.

## Checking your download

`checksums.txt` lists the SHA-256 of both files. In PowerShell: `Get-FileHash .\KyroDesktop-Setup-x64.exe`.

## Known limits

- Windows 10 and 11 on x64 only for now. Linux comes later; there is no macOS build.
- It needs the Microsoft Edge WebView2 Runtime. Windows 11 always has it; on Windows 10 the installer tells you if it is missing.
- The programs are not signed, so SmartScreen warns on the first run.
- Scrolling up through turns not yet drawn can still move what you read by a few pixels as each one is drawn (at most 15 px a turn in our long test chat).
- At the smallest window size (880×560), the right drawer covers Send. It lies over the conversation by design, and Esc closes it.
- The first run's import of Kyro Code settings that include a Kyro server can stop at "Kyro has no model yet", and its Connect a server then asks to name a server that already exists.
- A full-page picture holds at most 5,000 px of the page, and says so for a longer one.
- Kyro fetches a link again for each answer you give, so a large repository takes a moment between the questions.
- Turning Share with Kyro Code on or off applies to the sessions opened from then on.
- Kyro Cloud: pictures up to 4 megapixels (2048×2048), a larger one is scaled down; stickers and video animations are not included; a song waits its turn on the console's shared queue. Songs and animations play only in Kyro Desktop's window, not on the console's page.
- Memory and CPU use are about as in 0.1.3. Measured for this release with a test model server, with the app run as you run it: about 310 to 317 MB with one idle session (0.1.3: 311 to 315 MB) and under 1.5 % of one core idle. While a reply streams at 1,000 tokens a second, it uses about a third of one core (33 to 37 %, against 28 to 31 % for 0.1.3 in the same runs). Scrolling a long chat with the mouse wheel kept the screen's full frame rate in both versions.
- When several cards wait at once, the one shown does not yet say "1 more waiting".
- A model server that refuses every request that offers tools gets an error on each turn; Kyro does not yet try again without tools.
- The Anthropic API is used directly only at api.anthropic.com; any other address is spoken to as an OpenAI-compatible server.
