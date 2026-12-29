Kyro Desktop 0.1.3 adds skills from a link with a switch for each one, memory between conversations that is read only when a message is about it, and Kyro Cloud: Sparky, pictures and songs for anyone signed in with a Kyro account.

## Skills

Settings has a new **Skills** section, after Extensions. It works with no project open.

- **Add from a link.** Paste a GitHub or GitLab link (a repository, a folder or one SKILL.md), a Claude Code plugin or marketplace, a pi package, a DeepSeek Harness skill, a `.zip` or `.skill` file, a folder, or `claude:`, `pi:` or `dsh:` and a skill's name. Tick **This project only** to keep it in the project. Kyro shows what the link adds and asks once: where it is from (with its commit), each skill and its line, the scripts it carries, and whether anything in it would run.
- **A collection** (a repository of many skills) opens a list to tick the ones you want, each with its line (and its scripts, the keys it names), and **All**. The list says where they are from (with its commit) and is the question itself: **Install** adds the ticked skills at once, as they only add instructions; a plugin among them that runs programs asks again with what it runs. Nothing ticked installs nothing.
- **Nothing in an import runs when it is installed.** Hooks and MCP servers that come with a plugin stay off. The bundle's row says "Programs off · Turn on…", and turning them on shows each command first.
- **Found on this computer** lists the skills of Claude Code, pi, DeepSeek Harness, Codex, the shared `.agents` folder and Kyro Code. **Import…** copies the ones you tick in its list (each with its line: the list is the one question); **Use in place** reads that app's folder as it is, so the skills change when that app changes them. A skill of Kyro Code's own is copied into Kyro Desktop's own folder.
- **Your skills** are grouped by where each comes from (installed from links, yours, this project's, plugins, other apps' folders, built into Kyro), each with its own switch. An import's bundle has a switch for the whole bundle, **Update** (it shows what changed upstream and asks), **Go back one version**, and **Remove**, whose confirm says the folder it deletes; one shared with Kyro Code goes from Kyro Code too, and the confirm says so. "Check for updates" looks at every import at once: one list of those with updates, what each changes above it, and **Update**. A plugin added in Extensions is removed as Extensions does; its hooks and servers run while it is on.
- The section says how much of the prompt the list of skills takes ("Skills in the prompt: 12.4 KB of 32 KB"). A skill past that budget is listed by its name only; turning skills off makes room.
- A change applies to new conversations. An open session that is not working loads it at once; one that is working loads it once its turn is over.
- Each app's yes to an import's hooks and MCP servers is its own, for what they run then: Kyro Desktop's switch never changes Kyro Code's, and an update in either app that changes what runs needs a new yes in both.
- In a conversation, "add this skill <link>" works too: the same one question shows in the window, what the import would run shown exactly as written, and the conversation says to turn its programs on with **Turn on…** in its row in Settings › Skills. A link the model found by itself is always shown to you first, in every mode: Kyro asks whether to look at it before anything is fetched, then asks about the install.
- A no holds: a no to looking at a link holds for the rest of the turn, and the model is told that a no to an install covers every other way too (git, a download, a copy).
- **Skill folders are asked about.** A write into a skill folder by anything but Kyro's own install (the model cloning a repository into `.pi\skills`, copying into `.claude\skills`, a download there) is asked every time, in every mode, Bypass included, as a change to your instructions is: "Write .pi/skills/pi-skills into the skill folder .pi/skills, outside Kyro's own install? Kyro's own install keeps skills on its Skills list, with on/off and updates; skills put there by hand get no updates. Say No and Kyro can install them that way." After a no, the model is told to install through Kyro instead, which asks its own question. The skill folders are a project's `.kyro\skills`, `.kyro\plugins`, `.agents\skills`, `.claude\skills` and `.pi\skills`, your `~\.agents\skills`, `~\.claude\skills`, `~\.claude\plugins` and `~\.pi\agent\skills`, and Kyro's own, also where a link or a junction leads them. A change to a file a skill folder already holds is asked too; reading one asks nothing.
- Skills are guidance: the model reads one when a task needs it, and nothing in a skill runs by itself.
- **Other apps' skill folders** (read in place) moved here from Extensions. Extensions keeps MCP servers, plugins, hooks, your agents and your commands, with a row that leads to Skills.

## Memory

Settings has a new **Memory** section, after Skills. It works with no project open, and shows what the model saved as soon as you come back to the window.

- **Notes**, yours (every project, and Kyro Code's too while shared) and this project's, 50 at a time (**Show more**). Search them by an address, a container ("CT 132"), a subject or any words; show this project's, yours or every project's; filter by kind. Change a note, undo its last change, move it to yours or to this project, delete it, or add one.
- **Machines**: the computers Kyro worked on over ssh, scp and pct, by address, container and the names in your `~/.ssh/config`, with what it ran on each and when, also when a command failed (the last three visits, all of them once you open one). Forget one when it is gone.
- **Switches**: Memory on or off and Automatic saving on or off (each session takes them at its next new conversation), and Share with Kyro Code (the sessions opened after it).
- Memory is no longer part of every prompt. Kyro reads a note only when your message names what it is about, or when the model searches its memory, and the conversation says so under your message ("From memory: …"). So a new conversation starts with the same prompt as the last one, and the server can reuse what it stored.
- Notes saved before this version are no longer read in every conversation either. A rule for how Kyro should work ("always use pnpm", "answer in British English") belongs in your instructions (Settings › Instructions), which Kyro reads every time; in a conversation, Kyro asks before it puts one there.
- Saving the same subject again updates the note instead of saving it twice; the old text can be brought back with Undo. Passwords, keys and tokens are never kept, also when written loosely ("root pw: …", "Wi-Fi key: …").
- **Shared with Kyro Code.** The installed Kyro Desktop and Kyro Code on the same computer keep one memory and the same skills added from links (in `~\.kyro`). Each app keeps its own switches: a shared skill that Kyro Code has turned off says "off in Kyro Code". Turning sharing off asks first and says what stays with Kyro Code (its notes and its skills added from links, nothing deleted); Settings › Skills says so while it is off. The portable app keeps its own memory.
- A note about a machine or about you is kept for every project, whatever scope the model gives it, also when it updates one.
- A password typed in the conversation ("my root password on the Proxmox host … is …") is held for that session only, and the model is told memory never keeps it.
- The memory tool is called Memory in the conversation, also in conversations saved before.
- The section that was "Instructions and memory" is now **Instructions**, with a row that leads to Memory.

## Kyro Cloud

Kyro Cloud is for a Kyro account signed in on the Kyro console (kyro.skynest.uk). A server added with an API key does not get it. Its key stays on the console; Kyro Desktop never sees it.

- **Sparky** shows in the model picker under "Kyro Cloud": a chat model with a 1M context that sees pictures.
- **Pictures.** With any model, Kyro can make a picture, change one you attached, and remove a background, upscale, restore a face or animate one. The picture shows in the conversation; a click opens it over the conversation, which stays where you were. **Save a copy…**, **Show in folder** and **Open** are under it. An animation shows as its first frame with "▶ moving" and plays in the viewer.
- **Songs.** Kyro can make a song from a description, with your lyrics or ones it writes. It plays in the conversation (play, seek, its length), with its lyrics, **Save a copy…** and **Show in folder**. Songs are for personal use only.
- What Kyro Cloud made stays after a reload, in a reopened conversation's history (with when it was made and in which turn), in the Pictures tab, in a forked conversation and in the sessions view.
- **Settings › Models and servers** has a Kyro Cloud card: what it offers and where pictures and songs are saved (**Show folder**), or why it is not available (switched off for your account or on the console, not signed in, with a **Sign in** button, a server that uses a key, not set up, no answer).
- Files are saved in Kyro Desktop's own folder, under `media\<project>` (`%APPDATA%\Kyro Desktop\media\<project>`; the portable app's `Kyro Desktop Data\media\<project>`), and the model is told each file's path. Kyro never deletes anything there.
- Making a picture or a song sends your words, and maybe pictures, to the console: it is asked in Ask and allowed in Auto. A picture from outside the project is asked about in Auto too, and one on another computer's share is never sent.
- Signed out, or with only other servers or a console set up with an API key, there is no Sparky and Kyro cannot make pictures or songs.

## Fixed

- The status bar's own command (Settings › Appearance) shows its line when Kyro Desktop is started from the Start menu or PowerShell, where Git's `sh` is not on PATH: it runs with Git Bash, or PowerShell where there is no Git.
- A background or tracked agent shows as one work item, never two with one left running for good.

## Updating from 0.1.2

The installed 0.1.2 looks for a new version a minute after it starts and every two hours, or at once with Check now in Settings › Updates and about. When it finds 0.1.3, press Install and restart (with **Install on their own**, it installs when you quit). Your sessions, settings, sign-ins and the desktop shortcut are kept.

- **With Kyro Code on this computer**, the first start of 0.1.3 copies your Kyro Desktop memory notes into the shared memory (`~\.kyro\memory`) once. A note that is there already is not copied again, a note Kyro Code changed or forgot since 0.1.2 copied it stays as Kyro Code has it, and your old notes stay in Kyro Desktop's folder. If Kyro Code is installed later, sharing and this copy start at the first start after it. Turn Share with Kyro Code off in Settings › Memory to keep Kyro Desktop's memory on its own. Update Kyro Code to 0.1.81 too: an older Kyro Code reads the shared notes with the lines Kyro now keeps at their top (kind, subject, an earlier text) in every prompt.
- Skills, commands and plugins you had stay where they are and keep working.
- Without Kyro Code, nothing moves: Kyro Desktop keeps its own memory as before.

The portable app does not update itself. Download the new `KyroDesktop-x64.exe` and put it where the old one was. Its `Kyro Desktop Data` folder stays as it is, with its own memory.

## How to install

1. Open https://kyro.skynest.uk/kyro-desktop and download `KyroDesktop-Setup-x64.exe`.
2. Run it. It needs no administrator rights: it installs for you only, into `%LOCALAPPDATA%\Programs\Kyro Desktop`. Its first box lists what it adds before it changes anything, and has a **Check for updates** tick.
3. Windows SmartScreen may warn the first time, because the program is not signed: choose "More info", then "Run anyway".
4. Open Kyro Desktop. The first run helps you connect a model: sign in to the Kyro console, pick a cloud provider, enter the address of your own server, or import your Kyro Code settings (your Kyro Code folder is only read, never changed). When Kyro Desktop shares Kyro Code's memory, the import says "Memory: shared with Kyro Code" and copies none; the skills Kyro Code added from links are shared too ("Skills added from links: shared with Kyro Code"), never copied.

To remove it, use Settings › Apps › Installed apps › Kyro Desktop › Uninstall. Memory and skills added from links that Kyro Desktop shares with Kyro Code stay in Kyro Code's folder. For a silent install, run `KyroDesktop-Setup-x64.exe /S` (`/desktop` adds a desktop shortcut, `/noupdates` turns the update check off). `KyroDesktop-x64.exe` is the portable app: one file, no install, everything in a `Kyro Desktop Data` folder beside it.

## Checking your download

`checksums.txt` lists the SHA-256 of both files. In PowerShell: `Get-FileHash .\KyroDesktop-Setup-x64.exe`.

## Known limits

- Windows 10 and 11 on x64 only for now. Linux comes later; there is no macOS build.
- It needs the Microsoft Edge WebView2 Runtime. Windows 11 always has it; on Windows 10 the installer tells you if it is missing.
- The programs are not signed, so SmartScreen warns on the first run.
- Kyro fetches a link again for each answer you give, so a large repository takes a moment between the questions. If it changed in between, Kyro shows the question again and says so.
- Turning Share with Kyro Code on or off applies to the sessions opened from then on: an open session keeps the memory it started with until it ends.
- Kyro Cloud: pictures up to 4 megapixels (2048×2048), a larger one is scaled down; stickers and video animations are not included; a song waits its turn on the console's shared queue.
- A song file changed on disk to one of the same size says "no longer at …" only once its card comes into view, not as the conversation opens.
- Songs and animations play only in Kyro Desktop's window. With remote control on, the console's page (also on a phone) shows the pictures Kyro Cloud made, an animation as its still, but never gets the songs or the animations themselves. Playing them on an iPhone is not part of Kyro Desktop.
- With Share with Kyro Code on, **Check for updates** looks at the shared imports first; Kyro Desktop's own imports (a Kyro Code skill imported into it) are looked at on the next press when the shared ones had updates.
- Memory and CPU use as the 0.1.1 notes say. Measured again for this release in the window with a local model writing 536 tokens a second: about 357 MB with one idle session, 0.1 % of one core idle, and about a third of one core (34 %) while the reply streams.
- When several cards wait at once, the one shown does not yet say "1 more waiting".
- A model server that refuses every request that offers tools gets an error on each turn; Kyro does not yet try again without tools.
- The Anthropic API is used directly only at api.anthropic.com; any other address is spoken to as an OpenAI-compatible server.
