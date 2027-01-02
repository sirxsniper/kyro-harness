# Privacy

This policy covers the two programs built from this repository:

- **Kyro Code**, the terminal app (`kyro`), on macOS, Linux and Windows.
- **Kyro Desktop**, the desktop app: on Windows installed (`KyroDesktop-Setup-x64.exe`) or portable (`KyroDesktop-x64.exe`), and on a Mac (`Kyro Desktop.app`).

Last changed 2 January 2027. Changes to this page are in the repository's history.

## In short

- Neither app has telemetry, analytics, usage statistics, crash reporting, advertising or an install ID. Nothing about you or your work is sent to the project or its author.
- Your messages, code, files and pictures go only to the model servers you set up, and to the services you choose to use: a Kyro account sign-in and its Kyro Cloud, remote control, MCP servers, plugins and skills you add from a link.
- On its own, each app does one thing over the network: it asks GitHub whether a newer version is out. The request carries no personal data, and you can turn it off.
- When the model searches the web, the search goes to the Kyro console you are signed in to (its own SearXNG), then to a SearXNG you set up, and to Exa only when neither answers. In Ask mode you are asked first, and a rule turns it off for good.

## What is sent, where and when

### The check for a new version (on unless you turn it off)

**Kyro Code** asks GitHub for the newest release:

- **Where:** `https://api.github.com/repos/sirxsniper/kyro-harness/releases/latest` (GitHub).
- **What:** one request with the headers `Accept: application/vnd.github+json`, `X-GitHub-Api-Version: 2022-11-28`, Go's standard `User-Agent` (`Go-http-client`), and `If-None-Match` with the tag GitHub gave the last answer, so it can answer "nothing new". Not your Kyro version, your system, an ID, your project or anything you typed: Kyro compares the answer with its own version on your computer.
- **A GitHub token, only when you run `kyro update`:** the check never sends one, nor does the download when Updates is **Install automatically**, so GitHub cannot tell whose Kyro Code asked. When you run `kyro update` (or `kyro update v0.1.72`) and `KYRO_GITHUB_TOKEN`, `GITHUB_TOKEN` or `GH_TOKEN` is set, or the GitHub CLI is signed in (`gh auth token`), Kyro Code sends that token with its requests to GitHub, so GitHub's rate limit counts your account instead of your address. GitHub then knows which GitHub account asked. The token goes to GitHub and nowhere else. Kyro Code's install scripts (`install.sh`, `install.ps1`), which you run too, read the newest release and download it the same way, token included.
- **When:** at start, when the last check by any Kyro Code on this computer is more than an hour old, and every 2 hours while the screen is open. Every Kyro Code on the computer shares the last answer (`~/.kyro/update.json`), so GitHub is asked at most once in that time. `kyro -p`, `kyro bg`, `kyro --rpc`, background remote-control sessions (`kyro --rc`), the engine inside Kyro Desktop and builds made from the source never check.
- **Turn it off:** `/settings` → **Updates** → **Off** (it is saved as `"updates": "off"` in `~/.kyro/settings.json`). **Tell me** (the default) only shows that a new version is out; **Install automatically** also downloads it. When the install scripts finish, they say that Kyro Code checks, how to turn it off and where this page is.

**Kyro Desktop**, installed, asks GitHub for its releases:

- **Where:** `https://api.github.com/repos/sirxsniper/kyro-harness/releases?per_page=40` (GitHub).
- **What:** one request with the headers `Accept: application/vnd.github+json` and `User-Agent: kyro-desktop/<version>` (for example `kyro-desktop/0.1.5`). No token, no ID, nothing about you or your work.
- **When:** a minute after the app starts, then every 2 hours while it runs, and when you press **Check now** in Settings › Updates and about. The portable app, the Mac app and development builds never check. The installer's first box and the first run's welcome say that the app checks, and how to turn it off.
- **Turn it off:** Settings › Updates and about › **Updates** › **Off**, or clear **Check for updates** in the installer's first box (`/noupdates` for a silent install, `KyroDesktop-Setup-x64.exe /S /noupdates`). The app then looks only when you press **Check now**. **Tell me** (the default) only tells you; **Install on their own** also downloads a new version and installs it when the app quits. The choice is saved as `"updates"` (`notify`, `auto` or `off`) in `%APPDATA%\Kyro Desktop\desktop\prefs.json`, and an update over an existing install keeps it.

As with any connection, GitHub sees your IP address and the time of the request. GitHub's own [privacy statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement) covers what it does with them.

### Downloading an update (only when you ask, or set it to automatic)

- **Kyro Code** downloads the build for your system (for example `kyro-windows-amd64.exe`) and the release's `checksums.txt` from GitHub when you run `kyro update`, or by itself when Updates is **Install automatically**. The same token rule applies. Nothing is installed unless the download matches its checksum.
- **Kyro Desktop** downloads `KyroDesktop-Setup-x64.exe` and `checksums.txt` from the release on GitHub when you press **Install and restart** (or **Install a version…** or **Go back to the previous version**, for that release), or by itself when Updates is **Install on their own**, with the same `User-Agent`. It keeps the download in `%APPDATA%\Kyro Desktop\cache\updates` and installs it only if its size and SHA-256 match the release.

### Your model servers (what the apps are for)

- **Where:** only the servers you add: a Kyro console, a cloud provider (OpenAI, Anthropic and the others listed in the README), an open-source server on your computer or network, or any address you type.
- **What:** your messages and the conversation, the files and command output the model reads, pictures you attach, your key or sign-in token for that server, and a `User-Agent` of `kyro-harness/<version> (<system>)` (Kyro Code) or `kyro-desktop/<version> (<system>)` (Kyro Desktop). Anthropic is reached through Anthropic's own library, which adds its standard headers; its telemetry is turned off.
- **When:** when you connect (the server's model list) and at every step of a conversation. Kyro also asks the server for a weekly allowance (`/usage`, with the same key) at start, on connecting and when you change model; a Kyro console has one, and other servers answer that they have none.
- **Finding servers:** at the first start, Kyro looks for model servers running on this computer (`localhost` only). Nothing leaves the computer for this.
- **Turn it off:** remove the server under `/connect` or Settings › Models and servers.

What a provider does with what you send it is up to that provider and your agreement with it.

### Web search and web pages (when the model uses them)

- **Where:** for `web_search`, first the Kyro console you are signed in to (or set up with a key), which searches its owner's SearXNG; then the SearXNG that `KYRO_SEARXNG_URL` or `searxng_url` in your settings (Settings → SearXNG address) names; Exa's hosted service (`https://mcp.exa.ai/mcp`) only when neither answers or finds anything relevant. For `web_fetch`, the site itself, and Exa only for a page the site would not give Kyro (refused, rate-limited, a bot check, not text, unreachable) and for a public PDF, which Kyro does not read itself.
- **What:** for `web_search`, the search words (to the console with your sign-in or key, as its own requests go); for `web_fetch`, the address of the page. Pages on this computer or your local network (private and link-local addresses, and 100.64.0.0/10, the range Tailscale gives its machines) are always read directly and never named to Exa. The words sent to a SearXNG lose its own syntax first (a leading `!`, `?`, `:` or `<` on a word), so a query cannot switch it to other engines. With an Exa key you saved, the key goes to Exa too. The `User-Agent` is `kyro-harness`.
- **When:** only when the model calls one of these tools for your task. In **Ask** mode you are asked before each one, unless you told Kyro not to ask again about web searches and pages in this project; in Auto and Bypass they run without asking. `kyro doctor`, `/connect` and Kyro Desktop's **Check this setup** open a connection to Exa to say whether it answers, with no search.
- **Turn it off:** add a deny rule to your settings file, `~/.kyro/settings.json` for Kyro Code or `%APPDATA%\Kyro Desktop\settings.json` for Kyro Desktop:

  ```json
  "permissions": { "deny": ["web_search", "web_fetch"] }
  ```

  Answering **No** in Ask mode also stops that one call. Exa's [privacy policy](https://exa.ai/privacy-policy) covers what it does with your searches and the pages it reads.

The `screenshot` and `browser` tools open pages in a headless browser on your computer, so those pages are fetched from your computer directly. In Ask mode, acting on a site that is not on this computer asks first.

### Kyro account sign-in (only if you choose it)

- **Where:** the Kyro console you sign in to (for example `https://kyro.skynest.uk`, run by the project's author), at the sign-in addresses it publishes (`/.well-known/oauth-authorization-server`).
- **What:** a standard device sign-in (OAuth 2.0); after it, the access token with each request to that console, and refreshes of that token.
- **When:** only after you pick **Sign in with your Kyro account**, `kyro login`, or the sign-in in Kyro Desktop's first run or settings. An API key needs no sign-in.
- **Turn it off:** `kyro logout`, or Sign out under Servers and keys. Until then the tokens are kept in a file for that console in the `signin` folder of the app's own folder (`~/.kyro/signin`, `%APPDATA%\Kyro Desktop\signin`), never in the system key store.

### Kyro Cloud (only signed in with a Kyro account)

- **Where:** the Kyro console you signed in to with your Kyro account, and from there the picture and song service its owner set up. The console holds that service's key; the apps never see it. See [kyro-cloud.md](kyro-cloud.md).
- **What:** for `make_picture`, `retouch_picture` and `make_song`, what the model writes for the call (a picture's description, a song's style and lyrics) and the pictures it names, fitted first (at most 2048 pixels on the long edge); with your sign-in token. Sparky, picked as the model, gets the conversation like any model on that console. To know whether Kyro Cloud is on for your account, each start asks the console (`/v1/cloud`, with your sign-in, nothing about your work); Kyro keeps the last answer in `~/.kyro/cache/kyro-cloud/` (no token in it).
- **When:** only when the model calls one of the three tools, and any chat model can, local ones too. They are judged as the web is: asked in **Ask** mode, allowed in Auto and Bypass. A picture is sent only as `read_file` would read it, so a secret file is never sent unasked.
- **Turn it off:** `"kyro_cloud": {"tools": false}` in `~/.kyro/settings.json` (Kyro Desktop: `%APPDATA%\Kyro Desktop\settings.json`) takes the tools away, or a deny rule (`"deny": ["make_picture", "retouch_picture", "make_song"]`); signing out ends all of it. The console's owner can switch Kyro Cloud off for everyone or for one member.
- **What stays on your computer:** the pictures and songs made, in `~/.kyro/media/<project>/` (Kyro Desktop: its own folder's `media`) or where `save_as` says. Kyro never deletes them.

### Remote control (only while you turn it on)

- **Where:** your Kyro console, over HTTPS with your Kyro account sign-in.
- **What:** what the session shows on screen from the moment you turn it on: your messages and their files, the replies, tool calls and their output, the status bar. Passwords and keys you typed or pasted are sent as their `$NAME`, never their value. Files you send from the page pass through the console, which keeps them in memory only until the remote ends, and are saved on your computer (other than pictures and small texts, in the project's `.kyro/uploads/`).
- **When:** only after `/remote-control`, `kyro --rc`, or Settings › Remote control in Kyro Desktop. It never starts by itself.
- **Turn it off:** `/remote-control off`, **End** on the page, signing out, or quitting the session. See [remote-control.md](remote-control.md).
- **What stays on your computer:** the page's address, saved with the conversation, so it opens the same page again. The link has no key of its own: it uses your Kyro account sign-in.

### Extensions you add

MCP servers, plugins and hooks reach only the servers, repositories and commands you add. `kyro plugin add` and `update` fetch the plugin's git repository. `kyro skill add` and `update` (and Kyro Desktop's Settings › Skills, and the model's `skill` install, which asks first) fetch what the link names, over https only: from GitHub (`github.com`, `codeload.github.com`, `raw.githubusercontent.com`), GitLab, Codeberg, the npm registry (`registry.npmjs.org`) or the address you give; nothing in an import runs when it is fetched or installed, and its hooks and MCP servers stay off until you say yes. Found on this computer reads other apps' skill folders here and sends nothing; `kyro mcp login` signs in to that MCP server, and its sign-in is kept where the keys are (below). A key you write out in an MCP server's settings is saved in that settings file as it is, unless you take the `${NAME}` Kyro offers in its place, which reads it from your environment. Kyro adds none of these by itself.

### Commands the model runs

The model can run commands and programs for your task, and they may use the network. They run under the permission mode you choose: **Ask** asks before every command that can change something, and Auto asks before risky ones. See [permissions.md](permissions.md).

## What is never sent

- No telemetry, analytics, usage statistics, crash reports or install IDs, to anyone.
- Bug reports (`/debug` in Kyro Code, **Save a bug report** in Kyro Desktop) are saved on your computer only. Nothing uploads them; share one yourself if you want to.
- Kyro Desktop's window (Microsoft Edge WebView2) runs with its background networking and component updates turned off.

## What stays on your computer

**Kyro Code** keeps everything in `~/.kyro` (or the folder `KYRO_HOME` names): settings, sessions, memory, the plugins and skills you added (`plugins/`, a plugin's own data in `plugins-data/`), the pictures and songs Kyro Cloud made (`media/`), Kyro Cloud's last state (`cache/kyro-cloud/`), undo snapshots, Kyro account sign-ins (a file for each console in `signin/`), logs, and `update.json`. API keys, the Exa key and MCP sign-ins are in the system key store (macOS Keychain, Linux Secret Service, Windows Credential Manager); they go in `keys.json` in that folder where there is no store, where it refuses a key, and on Windows for a folder that `KYRO_HOME` puts anywhere but `~/.kyro`. A key read from an environment variable is never saved. A project's own plans, rules and uploads are in its `.kyro` folder.

On macOS and Linux, Kyro makes its sign-in files and `keys.json` readable only by you. On Windows it sets no permissions of its own: they take the folder's, and `~/.kyro`, in your own profile, is closed to other accounts on the computer (not to its administrators). A `KYRO_HOME` elsewhere is as open as that folder.

**Kyro Desktop** keeps everything in `%APPDATA%\Kyro Desktop` (sessions, settings, logs, downloaded updates, Kyro account sign-ins, a file for each console in `signin\`), with the window's web data in `%LOCALAPPDATA%\Kyro Desktop\WebView2`. API keys, the Exa key and MCP sign-ins are in Windows Credential Manager, under names that start with `Kyro Desktop/` (a key it refuses goes in `keys.json` in `%APPDATA%\Kyro Desktop`). Its memory and the skills it adds from links are there too, unless it shares Kyro Code's (`~/.kyro/memory` and `~/.kyro/plugins`, below). Both folders are in your own profile: other accounts on the computer cannot open them (its administrators can).

On a Mac, Kyro Desktop's folder is `~/Library/Application Support/Kyro Desktop` (read it for `%APPDATA%\Kyro Desktop` wherever this page names that), and its API keys, the Exa key and MCP sign-ins are in the macOS Keychain, under the service `kyro-desktop`. To remove it, quit it and delete `Kyro Desktop.app`; its folder and Keychain items stay until you delete them.

The portable app keeps all of it in the `Kyro Desktop Data` folder beside itself, its keys and MCP sign-ins too (in `keys.json` there), never in Windows Credential Manager. Anyone who can open that folder can read them, so put the portable app in a folder only you can open.

Kyro Desktop looks in Kyro Code's folder only to offer, and on your yes run, the import of your Kyro Code settings, and, when Kyro Code is on this computer, to share its memory (`~/.kyro/memory`) and the skills added from links (`~/.kyro/plugins`): the installed Kyro Desktop then keeps its new memory notes and the skills it adds from links there, beside Kyro Code's (below). It changes nothing else there. Without Kyro Code, or with sharing turned off in its settings, and always in the portable app, it keeps them in its own folder.

**Memory** ([memory.md](memory.md)) is in `memory` in that folder: the notes you and the model saved, and the machines Kyro reached over ssh, scp, rsync or pct with up to 5 of the commands run there each turn. Passwords, keys and tokens are never saved in a note, also when written the loose ways people write them down (`root pw: …`, `Wi-Fi key: …`, `root / …`, `root:…`, another language's word for password, a token after its name). In the recorded commands, the passwords Kyro knows of and those given to a program by its own flag (`mysql -pX`, `--password=X`, `redis-cli -a X`, `docker login -p X`, `zip -P X`, `7z -pX`, `--authkey X`, an `Authorization:` header, `echo X | sudo -S`, what is piped into `passwd`, `chpasswd` or `smbpasswd`, also inside `bash -c '…'` and the like) are saved as `[hidden]`, a command that still looks like it holds one is not saved, and `user:password@host` keeps only the user; a password in a form Kyro does not know can still be saved, so keep passwords in a secret (`$KYRO_SECRET_n`) or a file rather than on the command line. Kyro reads `~/.ssh/config` only for its Host, HostName, User, Port and Include lines, never a key or `known_hosts`. Memory goes to the model only as the notes a message names, a command reaches or the model searches for, never as a whole. The installed Kyro Desktop uses Kyro Code's memory (`~/.kyro/memory`) when Kyro Code is on this computer, unless you turn that off in its settings, and on its first start that shares it copies its own notes there, leaving the originals; without Kyro Code, and in the portable app, it keeps its own. Each app keeps its own switches: `kyro memory off` (Kyro Code) or Settings › Memory (Kyro Desktop), or `kyro memory auto off` for the recording alone, stops it in that app, and its sessions take the change at their next new conversation; `kyro memory forget` deletes a note or a machine.

## Removing the apps and your data

- **Kyro Code:** `kyro uninstall` asks whether to remove the program only, or everything: the program, settings, sessions, memory and keys. When the installed Kyro Desktop shares Kyro Code's folder, removing everything also removes Kyro Desktop's memory notes and the skills it added from links, which are kept there, and the question says so.
- **Kyro Desktop:** Settings › Apps › Installed apps › Kyro Desktop › Uninstall. It removes the program, its shortcuts and its registry entries, and asks whether to delete `%APPDATA%\Kyro Desktop` (your Kyro account sign-ins with it) and `%LOCALAPPDATA%\Kyro Desktop` as well. What it shares with Kyro Code (its memory notes and the skills it added from links in `~/.kyro`) stays, as Kyro Code's; `kyro memory forget` and `kyro skill remove` take them away. Keys and MCP sign-ins in Windows Credential Manager stay there until you remove them there (Control Panel › Credential Manager › Windows Credentials, the entries that start with `Kyro Desktop/`). For the portable app, delete the program and its `Kyro Desktop Data` folder: its keys and sign-ins go with the folder.

## Contact

Questions about this policy, or about what the apps send, go to the project's [GitHub issues](https://github.com/sirxsniper/kyro-harness/issues). The source of both apps is public in this repository, so every claim here can be checked against the code.
