Kyro Desktop 0.1.2 says truly where your sign-in and your keys are kept, and the server's row in Settings reads cleanly at any width.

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

Placeholder: the remote-control changes go here.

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
