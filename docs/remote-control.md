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
when you open the session again later with `kyro -c`.

## What the page shows

The whole conversation, also what came before you turned remote control
on: your messages with their pictures and files, the replies as they are
written (markdown), the reasoning folded, every tool call with its full
input and its whole output, diffs, screenshots, the task list, workflow
phases, subagents and background jobs with their steps, notices and errors,
each turn's closing lines, and the output of the commands you run. Around
it: the status bar (model, mode, reasoning level, context, speed, the
week's allowance, branch), the working line, the sidebar's tasks and
running work, the box's suggestion, and the messages waiting.

## What the page can do

Everything goes through the same path as your keys, with the same
permission checks and mode: the page never decides anything Kyro would ask
you about.

- **Send a message**, with pictures, files and long pastes. While Kyro
  works it reads the message at its next step; "after this turn" keeps it
  for after the turn (Tab). A message is never run as a command, even when
  it starts with `/`. A `!command` runs as typed.
- **Run a slash command** from the menu, with completion of its words.
  What only the terminal can do is left out: `/copy`, `/terminal-setup`,
  `/hotkeys`, `/exit` and `/remote-control` itself.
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
  editor) is shown but not offered.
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
- Signing out (`kyro logout`, Servers and keys › Sign out, or on the
  console) ends remote control at once.
- 24 hours without activity end it too.

## Privacy

Kyro sends what the screen shows, with the same secrets kept out as in
the chat: a password or key you typed or pasted goes as its `$NAME`. Files
go to the console over HTTPS with your sign-in and live in its memory only,
until the remote ends. `~/.kyro/logs/remote.log` notes the connection's
events (frame types, numbers, close codes), never a token or any text.

## For developers

The protocol is the console's `docs/kyro-harness-remote.md`. Kyro's side is
`internal/remote` (the WebSocket, the transcript and its queue, the link,
files, the QR code, and a fake console for tests in `remotetest`) and the
screen's `internal/tui/remote*.go` (the items, prompts, commands and state).
