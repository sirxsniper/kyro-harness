# Remote control

Remote control shares the session in front of you with your Kyro console,
so you can watch it and drive it from a phone or a browser: everything the
screen shows, and everything its input allows.

```
/remote-control          turn it on (or show the address again)
/remote-control status   how it stands
/remote-control off      end it
```

`/rc` is the same command.

## Before you start

Remote control uses your Kyro account, never an API key:

1. Sign in on this computer with `kyro login` (or `/connect`, then **Sign in
   with your Kyro account**). A server set up with an API key gets "Remote
   control needs the Kyro account sign-in", and nothing connects.
2. Turn on two-step sign-in for your account on the console (Profile ›
   Security). The console asks for it before it opens a remote.

When you have more than one Kyro console, remote control uses the one the
model runs on, else the first one you are signed in to.

## Turning it on

`/remote-control` connects to the console and prints the page's address
with a QR code: scan it with the phone, or open the address in a browser
signed in to the same Kyro account. Nobody else can open it: for anyone
else the address is "Page not found". The console also lists the session
in its Chat tab, under Kyro Code, by this computer's name.

While it is on, the status bar has a chip:

- `⌁ remote` connected, no page open yet
- `⌁ remote · 2 watching` two pages open
- `⌁ remote · not connected, again in 8s` the connection dropped; Kyro
  connects again by itself, and the page catches up with what it missed

The address stays the same for this session, also after a reconnect, and
when you open the session again later with `kyro -c` (unless the
conversation is open elsewhere, when `kyro -c` goes on in a copy, which is a
new chat; `kyro --rc` says where it is open instead).

## The same chat every time

Every conversation is saved in a file of its own, and its remote id comes
from that file: the console turns it into the chat's address. So the same
conversation lands in the same chat every time, whether remote control
stopped a minute or a week ago: after a dropped connection, a console
restart, `/remote-control off` and on again, or Kyro Code closed and the
conversation reopened (`kyro -c`, `/resume`, `kyro --rc`). After a dropped
connection the page catches up with everything it missed. A Kyro Code that
starts again sends the conversation in brief when it connects (each earlier
turn's message and replies, and how many tool calls it made, under "the
conversation so far") and goes on from there.

- `/new` or `/resume` while remote control is on keeps the chat: the page
  follows the session, and the new conversation is recorded with that chat,
  so it comes back there too.
- A new conversation is a new chat: plain `kyro`, `/new` while remote
  control is off, `kyro --rc --new`.
- Only one Kyro Code sends a conversation's chat at once: a second one is
  refused, and says which process has it.

## In the background

```
kyro --rc [--bypass] ["task"]   start one here, in the background
kyro ps                         what runs (and what ended in the last day)
kyro logs <id> [-f] [-n <lines>]  what a session did
kyro stop <id|all> [--timeout s]  end one, or all: asked first, by force after 10 s
kyro --kill [--timeout s]         end every other Kyro Code process of yours
```

`kyro --rc` (`--remote-control`) starts a session with remote control on
and gives the terminal back once it is connected, with the page's address,
its QR code and the session id:

```
  ⌁ Kyro Code runs in the background with remote control on
  https://kyro.skynest.uk/remote/Q2x8Rk3vT9pLm0aZ1yXw7uBc4dEf6gHi

  Session 3f2a9c · D:\Projects\app · Velo · Bypass
  Continuing “Fix the login retry” (14 turns) in the same chat as before
  kyro logs 3f2a9c shows what it does · kyro stop 3f2a9c ends it · kyro ps lists them
```

- Which conversation: the one remote control last ran in this folder (so
  restarting it lands in the same chat), else the newest one here that was
  shown on the console, else a new one. `--continue` takes the newest
  conversation here, `--resume <n, id or name>` a given one (`kyro sessions`
  lists them), `--new` a fresh one.
- A conversation shared with `/rc` before v0.1.69 carries no record of it:
  run `kyro --rc --continue` (or `--resume <n, id or name>`) once, and it
  comes back in its own chat; from then on plain `kyro --rc` finds it.
- `--bypass` is `--mode bypass`; `--mode ask|auto|bypass` works as for any
  start. Questions, permission boxes and plans come to the page and wait
  for its answer.
- It needs the Kyro account sign-in and a chosen model, and never loads a
  model. A folder not trusted yet is asked about in the terminal, or
  trusted with `--trust`.
- `-w <name>` runs it in a git worktree of its own ([worktrees.md](worktrees.md));
  the page shows that folder and branch.
- Words after the options are the first message. `--output json` prints
  one JSON object.
- Already running for that conversation: it shows the address and starts
  nothing.
- `--fg` (`--foreground`) runs the same session in the terminal instead,
  with what it does on stderr; Ctrl+C ends it. For a service manager:
  `systemd-run --user kyro --rc --fg --trust`.

The session id is the first 6 characters of the conversation's remote id
(the `3f2a9c` of `kyro-3f2a9c…`, as `kyro sessions` shows it), not of the
page's address:
the same conversation keeps it, so `kyro stop 3f2a9c` then `kyro --rc
--resume 3f2a9c` lands in the same chat. `kyro stop`, `logs` and `--resume`
take any 4 or more of its characters.

What survives what:

- Closing the terminal, or an ssh logout: it keeps running.
- Signing out of Windows or macOS ends it. On Linux, where systemd-logind
  ends a user's programs at logout, it ends then too: use
  `systemd-run --user kyro --rc --fg --trust` there.
- In a container (`pct exec`, `docker exec`) it keeps running after the
  exec returns.
- On Windows, a terminal that ends the programs it started when it closes
  (some ssh servers, some editors) ends it too; the start says so.
- Nothing of the conversation is lost either way: it is saved as it goes,
  and `kyro --rc` in the folder brings it back in the same chat.

Ending it:

- `kyro stop <id>` (or `all`) asks the session to stop: its turn stops,
  the page is told, it says bye to the console and the conversation is
  saved. One that has not ended after 10 seconds is ended by force
  (`--timeout <s>`; `--timeout 0` waits as long as it takes and never
  forces). Not connected at that moment, there is no bye, and it says so.
- End on the page ends it too. So does signing out of its console, or
  removing that server, from the page's settings: nothing could reach it
  any more, so it ends, saved, and says how to bring it back.
- `kyro --kill` ends every other Kyro Code process of yours: each is asked
  to stop first (a background session says bye to the console and saves; a
  screen quits as `/exit` does; `-p` and `--rpc` stop their turn), and is
  ended by force after 10 seconds (`--timeout <s>`). It only touches
  programs it has proved to be Kyro Code from the program file itself, read
  and never run, running as you: never the Kyro engine or anything else
  named kyro, never the Kyro Code whose tool ran it.
- A stop from outside (`kyro stop`, `kyro --kill`, `kyro logout`, `kyro
  uninstall`) never ends what the session started: a command it was running
  is let go of and runs on, and so do its background jobs, as when it is
  ended by force. They are named with their PIDs ("Left running: …"), so
  you can end them yourself. This keeps an engine or a test stage a session
  started from being cut off mid-compute. End on the page, `/exit`, Esc and
  Ctrl+C in `--fg` still end what the session started, as in the screen.

## What the page shows

The whole conversation from the moment you turned remote control on: your
messages with their pictures and files, the replies as they are written
(markdown), the reasoning folded, every tool call with its full input and
its whole output, diffs, screenshots, the task list, workflow phases,
subagents and background jobs with their steps, notices and errors, each
turn's closing lines, and the output of the commands you run. What came
before you turned it on shows in brief, as a reopened conversation does
(each earlier turn's message and replies): the screen keeps the transcript
only while remote control is on, so a session's tool outputs (up to 16 MB)
are not held in memory for a page that is not there. Around it: the status
bar (model, mode, reasoning level, context, speed, the week's allowance,
branch), the working line, the sidebar's tasks and running work, the box's
suggestion, and the messages waiting.

## What the page can do

Everything goes through the same path as your keys, with the same
permission checks and mode: the page never decides anything Kyro would ask
you about.

- **Send a message**, with pictures, files and long pastes. While Kyro
  works it reads the message at its next step; "after this turn" keeps it
  for after the turn (Tab). A message is never run as a command, even when
  it starts with `/`. A `!command` runs as typed.
- **Any kind of file**, up to the console's limit per file. A picture or a
  text up to 200 KB is attached as at the terminal. Any other file (a
  `.zip`, a binary, a big file) is saved in the working folder under
  `.kyro/uploads/` (kept out of git, never over another file), and the
  message tells the model where, its size and kind (a `.zip`'s entries and
  top-level names). Nothing is unpacked or run: the model does that with
  its tools if the task needs it, under the same permission checks.
- **Run a slash command** from the menu, with completion of its words.
  What only the terminal can do is left out: `/copy`, `/terminal-setup`,
  `/hotkeys`, `/worktree`, `/exit` and `/remote-control` itself.
- **Change a setting**: the model, the mode (Shift+Tab steps it), the
  reasoning level, Ultracode and the filter where the model has them, how
  many subagents run at once, and the subagent and vision models. The
  model menu lists every model your servers give, with its description,
  its figures and which one is loaded: a model the console has not loaded
  asks first, on the page, and nothing loads without your yes. Everything
  else is reachable through `/settings` and `/model`, whose pickers and
  fields open on the page.
- **Answer a prompt**: a permission box (yes, yes and don't ask again, or
  no with what to do instead), a question, a picker and its keys, a field.
  Keys are typed in a password field and never shown or kept by the
  console. The first answer wins, the terminal's included. A row only the
  terminal can do (quitting at the folder-trust question, opening your
  editor, signing in to an MCP server) is shown but not offered.
- **Stop** the turn (Esc), or one background agent or job; the messages
  Kyro had not read come back to the page, never into the terminal's box.
- **Take back** what Kyro has not read yet, answer now (ctrl+s), and find
  files for `@` and earlier messages.

Nothing from the page touches what you are typing in the terminal: a
message refused there (Kyro is working and it is a `!command`, or no model
is chosen) is refused on the page, with Kyro's words. With no model
chosen the page says so and offers its model menu.

## Ending it

- `/remote-control off`, or quitting Kyro: the console is told, and the
  page says the session has ended.
- **End** on the page ends remote control (never Kyro); the terminal says so.
  A background session ends with it, since nothing else could reach it; it
  is saved, and `kyro --rc` brings it back in the same chat.
- `kyro stop <id>` and `kyro --kill` end a background session: it says bye
  first.
- `kyro logout` asks the background sessions on that console to stop while
  the sign-in still works, so they say bye.
- A background session that has not reached the console for 24 hours ends
  itself.
- Signing out (`kyro logout`, Servers and keys › Sign out, or on the
  console) ends remote control at once.
- 24 hours without activity end it too.

## Privacy

Kyro sends what the screen shows, with the same secrets kept out as in
the chat: a password or key you typed or pasted goes as its `$NAME`. Files
go to the console over HTTPS with your sign-in and live in its memory only,
until the remote ends. `~/.kyro/logs/remote.log` notes the connection's
events (frame types, numbers, close codes), never a token or any text.
A background session's `~/.kyro/run/<id>/session.log` holds what the page
shows (secrets kept out the same way), is readable only by you, and is
deleted 7 days after the session ended.

## For developers

The protocol is the console's `docs/kyro-harness-remote.md`. Kyro's side is
`internal/remote` (the WebSocket, the transcript and its queue, the link,
files, the QR code, and a fake console for tests in `remotetest`) and the
screen's `internal/tui/remote*.go` (the items, prompts, commands and state).
