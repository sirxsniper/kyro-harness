# Memory between conversations

Kyro keeps what a later conversation will need: notes about you and your machines for every project, notes for
this project, and a record of the machines it worked on over ssh, scp or pct with what it ran there. None of it is
in the system prompt, so the start of every request stays the same bytes from chat to chat (the model's server keeps
it): memory is read only when it is needed.

## When memory is read

- **Your message names something memory knows.** An IP address, a container (`CT 132`, `LXC 132`, `vm 105`),
  `user@host` of a known machine, a name a machine is known by (an address, a name saved in a note, an alias from
  `~/.ssh/config`: "connect to pve again"), or a note's subject (one rare word, or a phrase with at least one word
  that is not an everyday one: "charades page" counts, "the page" and "dev server" do not). Kyro adds the matching
  notes, newest first (at most 4 notes and 2 machines), to that message:

  ```
  [Kyro] From memory (the message names 192.0.2.50, CT 132); search memory for more:
  - [u-20261228-121530] host · ct132 charades: The charades page runs in LXC CT 132 ...
  - machine 192.0.2.4 CT 132 (root) · last used 28 Dec 12:05 in charades: systemctl reload nginx
  ```

  Each is shown once a conversation. Everyday words never count: "deploy the page" or "write fizzbuzz.py" reads
  nothing. A name that is a common word (`web`, `db`, `nas`) counts only as `user@web` or next to ssh, host, server,
  machine, box, connect, log in, LXC, CT or VM.
- **What a message brought is shown** under it, as a line of Kyro's: `From memory: ct132 charades (the message
  names CT 132)`, so you see when memory was used, and for what.
- **A command reaches a machine memory knows.** Its result gets what memory knows of it, once a conversation.
- **Host mode** (`/host`, `--host`) on a machine memory knows: what it knows joins the note that says host mode is on.
- **The model searches.** The `memory` tool's `search` finds notes and machines by words, an address or a container;
  `scope: all` searches every project. `session_search` finds what was said and the commands run in earlier sessions.

## What is saved

- **The model saves facts** with the `memory` tool: one fact a note, with a subject, so the same subject updates its
  note (the text it replaced is kept, so it can be undone). A note of nearly the same words is updated; a similar one
  is named so the model can update or forget it. Kinds `user` and `host` are yours (every project); the others are
  this project's.
- **Kyro records machines itself** (automatic saving): after each command, the machines it reached over ssh, mosh,
  scp, rsync, sftp, or pct and qm inside them, with up to 5 of the commands run there each turn. A password in a
  command is saved as `[hidden]`: the ones Kyro knows of (what you typed as a secret, `sshpass -p`, `curl -u`,
  `PGPASSWORD=`, a login in an address, a known token) and the ones a program takes by a flag of its own (`mysql -pX`,
  `--password=X` and its kin, `redis-cli -a X`, `docker login -p X`, `mongosh -p X`, `ldapsearch -w X`,
  `smbclient -U user%X`, `htpasswd -b`, an `Authorization:` or token header, `echo X | sudo -S`); a command that
  still looks like it holds one is left out, and `user:password@host` keeps only the user. A git remote
  (`ssh -T git@github.com`, user `git` anywhere) is not a machine. A remote command that failed still means the
  machine was reached (`systemctl status` of a stopped service exits 3); ssh's own failure (exit 255, no route,
  refused, a login that failed) records nothing, and a copy is recorded only when it worked. In host mode, every
  command is work on that machine. `ssh pve` and `ssh root@<its HostName>` are one machine when `~/.ssh/config` says
  so (Kyro reads its Host, HostName, User, Port and Include lines only, never a key).
- **Reminders**, at most one extra step a turn: when you ask Kyro to remember something and nothing was saved, and
  when it worked on a machine no note is about.
- **Never saved:** a password, key or token (or its `$KYRO_SECRET_n`), also as a login such as `root:pw@192.0.2.4`
  in a note's text or the machines it names: save how to get in instead ("key login as root"). A note holds at most
  600 characters; each scope at most 1,000 notes.
- **How to work** ("always use pnpm") is not a memory note: memory is not read in every conversation, so such a rule
  goes in KYRO.md (`~/.kyro/KYRO.md` for every project), and Kyro asks you before it changes that file.

## Where it lives

`~/.kyro/memory` (or `$KYRO_HOME/memory`):

```
user/<id>.md            yours: every project, both apps
<project-slug>/<id>.md  one project's (a Kyro worktree uses its project's)
<project-slug>/.project the project's folder
hosts/<name>.json       the machines, written by Kyro
```

A note is a text file with a few lines of front matter (kind, subject, hosts, tags, where it came from, when it was
changed, what it said before). Notes saved by Kyro v0.1.80 and older are plain text and are read as they are: like
every note, only when a message names what they are about or the model searches, no longer in every conversation, so
a rule among them ("use pnpm") belongs in KYRO.md; the first start after the update says how many there are, and
`/memory` moves one there. Kyro Desktop uses Kyro Code's memory when Kyro Code is on this computer (Settings, Memory;
the installed app, not the portable one), and on its first start that shares it copies in the notes it kept on its
own: a note Kyro Code has under the same id stays Kyro Code's (no second copy of an old text), and a note Kyro Desktop
0.1.2 had copied from Kyro Code and Kyro Code forgot since is not brought back. Without Kyro Code, Kyro Desktop keeps
its own memory, and starts sharing at its first start after Kyro Code is installed.

## Seeing and changing it

- `/memory` in Kyro Code, and Settings › Memory in Kyro Desktop: your notes, this project's, the machines; search,
  add, change, undo, delete; memory and automatic saving on or off.

  ```
  Memory · 12 yours · 5 this project · 4 machines · search, add, change or delete
    + Add a memory
    Search memory…
    Memory: on                     (enter switches it; saved to your settings)
    Automatic saving: on
  YOURS (EVERY PROJECT)
    host · ct132 charades: The charades page runs in LXC CT 132 …      28 Dec 12:15
  THIS PROJECT
    …
  MACHINES
    192.0.2.4 CT 132 (root)        last used 28 Dec 12:05 in charades
  ```

  A note: change it, undo its last change, move it to yours or to this project, move it to KYRO.md (for a rule of how
  to work, which KYRO.md has read in every conversation), or delete it. Move to KYRO.md shows the whole note first and
  says who saved it (you, or the model, maybe from something it read), then asks. A project's note goes to the
  instructions the project uses: its KYRO.md, or in a project with only a CLAUDE.md, CLAUDE.md itself or a new
  KYRO.md that starts with CLAUDE.md's text (a KYRO.md alone would take CLAUDE.md's place). In a folder that is not
  trusted no project file is read, so the note stays in memory. A machine: what was done there,
  a note about it, work there with `/host`, or forget it. Another project's note (from a search) is changed from that
  project. Nothing is loaded again: memory is in no prompt, so the model finds a change when a message names it or
  when it searches. `/settings` has the same switches and counts under Memory.
- `/host` with nothing after it offers the machines memory recorded, newest first (a container by the machine it runs
  on), and a row to type another one.
- On the command line:

  ```
  kyro memory list [--all]        your notes and this project's (--all: every project's)
  kyro memory show <id>           one note whole, with what it said before its last change
  kyro memory search <words>      notes and machines
  kyro memory hosts               the machines and what was done there
  kyro memory edit <id> [text]    change a note (no text: in your editor)
  kyro memory undo <id>           back to what it said before its last change
  kyro memory forget <id|machine> delete a note or a machine's record
  kyro memory on|off              memory on or off
  kyro memory auto on|off         automatic saving on or off
  kyro memory export [file]       every note as JSON lines
  ```

  Notes are named `u-<id>` (yours) and `p-<id>` (this project's).

## Turning it off

- `kyro memory off` (the setting `"memory": "off"`): Kyro neither finds nor saves memory; the notes stay.
  `kyro --no-memory` does the same for one session; in it, the switches in `/memory` and `/settings` change nothing
  and say so (memory is off until that session ends).
- `kyro memory auto off` (`"memory_auto": "off"`): no machines recorded and no reminders; memory is saved only when
  you ask, and found as before.

Either way the start of the prompt does not change: the first message of a conversation says so instead. Each app
keeps its own switches, also when Kyro Desktop shares Kyro Code's memory: Kyro Code's are in `~/.kyro/settings.json`
(`kyro memory`, `/memory`, `/settings`), Kyro Desktop's in its own settings (Settings › Memory), and a change in one
app never turns memory on or off in the other. A session takes its app's switches as its settings.json has them at
each new conversation: a change made with `kyro memory` in another terminal reaches a Kyro Code session already
running at its next `/new` (or a reopened conversation), and one made in Kyro Desktop's Settings › Memory reaches
Kyro Desktop's open sessions the same way, with no change to the start of the prompt, also when a skill changes
meanwhile; `/reload` takes them at once. A switch turned in the session's own `/memory` or `/settings` applies there
at once. Kyro Desktop's Share with Kyro Code applies to the sessions opened after it: a session keeps the memory it
started with until it ends.
