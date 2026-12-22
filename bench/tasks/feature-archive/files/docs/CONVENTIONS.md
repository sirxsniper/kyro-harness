# How shelf is built

A new command, or a change to one, keeps to these:

1. A command has its own file in `internal/cmd` and a line in `registry.go`, where they stand by name.
2. What a user reads comes from `internal/msg`, in English and in German. That goes for the help and for errors.
3. An error the user can cause has a code in `internal/fault` and a row in `docs/errors.md`. One code has one meaning; a retired code is never used again.
4. A command that takes several ids looks at all of them first. When one is wrong it changes nothing.
5. Whatever changes a note writes one line for each note to the audit log, after the notes are saved. The verb is the name of the command.
6. The time comes from the context, never from `time.Now`, and is stored in UTC.
7. A new field in `notes.json` is left out when it has no value, so a file that does not use it stays as it was.
8. `docs/commands.md` (by name), `completions/shelf.bash` and `CHANGELOG.md` (under Unreleased) go with the change.
