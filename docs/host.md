# Host mode

Host mode has Kyro work on another machine: a Proxmox node, an LXC, a NAS,
a Raspberry Pi or any Linux or macOS server you reach with ssh. The file
tools and shell commands act there, with everything they do here: the
diff before a change, the rule that a file is read before it is replaced,
the permission checks, and the list of changed files.

```
kyro --host root@pve1:/etc/pve
```

or, inside Kyro:

```
/host root@pve1:/etc/pve
/host            says where the tools work now
/host off        back to this machine
```

The part after the colon is the folder the work is in; without it Kyro
starts in your home folder there. A name from `~/.ssh/config` works as the
host, with its user, port and key.

## What works on the host

`read_file`, `write_file`, `edit`, `glob`, `grep_search` and
`run_shell_command` act on the host. Paths are the host's own: an absolute
path as it is, `~/` for the home folder there, and a relative path under
the folder the work is in. Your `!` commands run there too.

Everything else stays on this machine: `verify` and the project's checks,
the language servers, screenshots, the browser, web search and background
jobs. `repo_map` reads only this machine's project, so it is refused in host
mode.
`run_shell_command` with `is_background` is refused in host mode; start a
long job with `nohup` in the command instead.

A command on the host runs in a process group of its own there. When it
times out or you press Esc, Kyro stops that whole group on the host before
it says so, and where the host has GNU `timeout` the command also has a
time limit there, a few seconds past Kyro's, in case the connection drops.

Kyro makes a scratch folder of its own on the host as it connects
(`/tmp/kyro-<uid>-<random>`, only you can enter it) and sets `$KYRO_TMP`
to it for commands there; a file tool given `$KYRO_TMP/name` writes there
too. It removes that folder when you leave host mode or quit; the backups
below stay.

Both live under `/tmp` on the host. For a host whose `/tmp` is small or
mounted noexec, set `KYRO_HOST_TMP` to another folder there before you
start Kyro, for example `KYRO_HOST_TMP=/var/tmp kyro --host pi@pve1`.

## Logging in

Kyro uses the system's `ssh` and never asks for or keeps a password: it
logs in with your keys and your ssh agent, with `BatchMode` on. Add your
key to the host once (`ssh-copy-id root@pve1`) and connect once in a
terminal so ssh knows its host key.

On macOS and Linux, one connection is shared by every call (ssh's
`ControlMaster`, with its socket in Kyro's tmp folder, or in
`kyro-<uid>` in the system's temp folder when that path is too long for a
socket), so each tool call is quick; it closes when Kyro quits. Windows' ssh has no shared
connections, so each call logs in on its own.

When ssh fails, Kyro says why in one line: the connection was refused, the
name is not known, the host key is not known or has changed, or the login
was turned down. A command on the host that ends with code 255 itself (one
whose own ssh to another machine failed) keeps its output and its code.
A greeting the host's start-up files print is never taken for an answer.

## Writes and backups

File contents never go through a command line: they travel base64 encoded
on ssh's input, are written to a file beside the target and renamed over
it, so a file is never left half written. Its mode and owner are kept.

`read_file`, `write_file` and `edit` on a path that a link on the host
leads elsewhere, in its folders or at its end, are refused with the path
it really reaches; the call made again with that path is judged for where
it goes. The link itself stays as it is.

Before any change to a file that is there, Kyro copies it to
`/tmp/kyro-backup-<uid>/<date-time>/<path>.<n>` on the host, in a folder
only you can read, and names the copy in the result. If no copy can be
kept, nothing is written. `/undo` restores files on this machine only;
the copies on the host are how a change there is taken back.

Changed files show in the sidebar and the turn's summary as
`host:path`.

## Permissions

A command for the host is judged exactly as a command here, with the
host's paths: the folder the work is in counts as the project, so in Auto
an edit inside it goes ahead and a write to `/etc/ssh/sshd_config` outside
it asks; `rm -rf /` is blocked; reading `~/.ssh` there asks.

Kyro never looks up the host's paths on this machine. Where a verdict
here depends on what is on disk (does `git checkout main.go` name a file,
is `rm data` a file, does a folder hold a link), a path on the host counts
as one that may exist and may be a link, so the stricter answer holds.
Links the host's shell commands go through in their folders are not
followed; the file tools find those, as above.

"Yes, and don't ask again" for something on the host is kept for that host
alone, as a rule starting with `@user@host` in the project's settings: the
same command on another host, or on this machine, still asks. Rules that
ask or block hold everywhere.

## Memory

Turning host mode on records the machine in memory, and every command run
there is recorded as work on it (up to 5 commands a turn, passwords and
keys hidden), with `pct` and `qm` commands as work on that container or
VM; `kyro memory hosts` lists them. When memory has notes about the
machine, or work done there before, they come with the note that host mode
is on. The same holds for an `ssh`, `scp` or `rsync` the model runs outside
host mode. Automatic saving off (`kyro memory auto off`) records nothing.
See [memory.md](memory.md).

## Needs on the host

A POSIX shell, `base64` (or `openssl`), and the usual tools: `find`, `ls`,
`cp`, `mv`, `head`. `grep_search` uses `rg` when the host has it, else
`grep -rn`. `glob` lists the newest files first where `find` is GNU's;
elsewhere it sorts by name.
