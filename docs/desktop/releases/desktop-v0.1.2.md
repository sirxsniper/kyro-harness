Kyro Desktop 0.1.2 says truly where your sign-in and your keys are kept, the server's row in Settings reads cleanly at any width, and remote control has been tested from the console's web page, with what that found fixed.

## Where things are kept

Some sentences in the window said more than the code does. They now say what it does:

- **Your Kyro account sign-in** is kept in a file in Kyro Desktop's own folder (`%APPDATA%\Kyro Desktop\signin`), never in Windows Credential Manager. That folder is in your own profile, so other accounts on the PC cannot open it. The sign-in dialogs (in a session, in Settings and in the first run) and Settings › Models and servers now say so, with the folder. Before, Settings said "Keys and sign-ins live in Windows Credential Manager".
- **Keys** (a server's API key, the Exa key) **and MCP sign-ins** are kept in Windows Credential Manager by the installed app. The portable app keeps them in `keys.json` in its `Kyro Desktop Data` folder, where anyone who can open that folder can read them. Settings, the MCP sign-in dialog and the privacy policy now say which. Before, they said Windows Credential Manager for both.
- **A key from an environment variable** (the first run's key field): it is never saved, and never sent over plain http to a server off your local network. Before, the field said such a key is never sent off your network without asking, which was not so for an https server.
- **A key in an MCP server's settings** (Settings › Extensions): a key you write out is saved in the settings file as it is, unless you take the `${NAME}` Kyro offers in its place. Before, it said keys stay out of the file.
- **A password or key you type into the chat** (Settings › Permissions and safety): each use asks first, except in Bypass, and it is kept in memory only. Before, it said each use asks first.
- **Uninstalling** asks whether to delete your sessions, settings and Kyro account sign-ins, and says that keys and MCP sign-ins in Windows Credential Manager stay there either way.
- Kyro's own lines after a sign-in ("The sign-in is kept in …") say "readable only by you" only where that is so: in your own profile folder.
- The privacy policy says all of this, and how to remove what stays in Windows Credential Manager.

## Settings

- A signed-in Kyro console's row ("Signed in as … · Sign-in ends …") reads cleanly at every width. With the window at its smallest, the account goes on its own line under the server's name, and Test and the menu stay beside the name. Before, Test and the menu dropped to a line of their own. At wider sizes the accounts of all servers line up in one column.

## Remote control

Until now remote control was only tested from the app's side. For this release a session was watched from the console's web page, end to end: the real app, and a real Kyro console running on the test PC with test accounts and its test model (never the real console or a real account).

What was checked, and works:

- Signing in to the console with the code, then turning remote control on for a session.
- The page shows the conversation so far, and a new reply as it is written, with tool rows and their results and permission cards.
- The window says "1 watching" while the page is open, and "0 watching" when it closes.
- From the page: send a message, answer a permission card with yes, or with no and a reason (the model is told the reason), answer a question, change the mode, run a command such as /help, and stop a turn. Commands a page may not run (copy, keys, worktree, quit, remote control) are not offered there, and Kyro refuses them if one is sent.
- Another account and a browser that is not signed in cannot see or use the session.
- End on the page, and turning remote control off in the window, both end the page's view cleanly.
- When Kyro Desktop quits, the page says remote control ended. When you open the session again and turn remote control on, the same page comes back to life by itself.
- The page at phone width: everything fits, nothing scrolls sideways.

What was wrong, and is fixed:

- When remote control was ended from the page (End), by a sign-out or by the console, the window turned it off without a word. Now the conversation says why, and Settings › Remote control shows "Off" with the reason until you turn it on again.
- While a permission card waited, the page's row for writing a file said "Writing Write". Now it names the file.
- After Stop from the page, a "Stopping…" line stayed on the page for a minute under a turn that had already stopped. It is gone.
- Kyro Desktop now tells the console that it is Kyro Desktop. With the console's matching update, the page says "in Kyro Desktop" where it said "in the terminal" (for example "Remote control ended in Kyro Desktop."), and it shows "Writing a file" instead of the tool's name until the file's name is known.
- Settings › Remote control's list of what a page can do was wrong in two places. It said a page cannot run help: it can, but it cannot run keys. It said "It never loads a model": a page can choose a model that is not loaded, and it asks first. It now says "It never loads a model unasked."

## Updating from 0.1.1

The installed 0.1.1 looks for a new version a minute after it starts and every two hours, as Settings › Updates and about › Updates says, or at once with Check now. When it finds 0.1.2, press Install and restart (with **Install on their own**, it installs when you quit). Your sessions, settings, sign-ins and the desktop shortcut are kept.

The portable app does not update itself. Download the new `KyroDesktop-x64.exe` and put it where the old one was. Its `Kyro Desktop Data` folder stays as it is.

## How to install

1. Open https://kyro.skynest.uk/kyro-desktop and download `KyroDesktop-Setup-x64.exe`.
2. Run it. It needs no administrator rights: it installs for you only, into `%LOCALAPPDATA%\Programs\Kyro Desktop`. Its first box lists what it adds before it changes anything, and has a **Check for updates** tick.
3. Windows SmartScreen may warn the first time, because the program is not signed: choose "More info", then "Run anyway".
4. Open Kyro Desktop. The first run helps you connect a model: sign in to the Kyro console, pick a cloud provider, enter the address of your own server, or import your Kyro Code settings (your Kyro Code folder is only read, never changed).

To remove it, use Settings › Apps › Installed apps › Kyro Desktop › Uninstall. For a silent install, run `KyroDesktop-Setup-x64.exe /S` (`/desktop` adds a desktop shortcut, `/noupdates` turns the update check off). `KyroDesktop-x64.exe` is the portable app: one file, no install, everything in a `Kyro Desktop Data` folder beside it.

## Checking your download

`checksums.txt` lists the SHA-256 of both files. In PowerShell: `Get-FileHash .\KyroDesktop-Setup-x64.exe`.

## Known limits

- Windows 10 and 11 on x64 only for now. Linux comes later; there is no macOS build.
- It needs the Microsoft Edge WebView2 Runtime. Windows 11 always has it; on Windows 10 the installer tells you if it is missing.
- The programs are not signed, so SmartScreen warns on the first run.
- Memory and CPU use: see the 0.1.1 notes. This release was not measured again.
- When several cards wait at once, the one shown does not yet say "1 more waiting".
- Taking back a queued message takes back all of them, not only the newest.
- A model server that refuses every request that offers tools gets an error on each turn; Kyro does not yet try again without tools.
- The Anthropic API is used directly only at api.anthropic.com; any other address is spoken to as an OpenAI-compatible server.
- When you approve Kyro Desktop's sign-in on the console's page, the page still calls it "Kyro Code on <your PC>, Kyro Desktop on Windows 11" and says you can go back to Kyro Code.
