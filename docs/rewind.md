# /rewind

`/rewind` (or Esc twice while Kyro is not working) goes back to before an earlier message. Pick the message, then what goes back:

| Choice | What happens |
| --- | --- |
| Files and conversation | The files are put back as they were before the message, and the message and everything after it leave the conversation. |
| Files and conversation, keeping a note | The same, and Kyro keeps a short note of what was tried after the message. |
| Conversation, keeping a note | Shown instead of the one above when no snapshot of the files was taken before the message: the conversation goes back, the files stay as they are, and the note is kept. |
| Conversation only | The message and everything after it leave the conversation; the files stay as they are. |
| Files only | The files are put back; the conversation stays. |

Your message goes back into the input box to change and send. A choice is offered only when it can be done: files need a snapshot (git installed, snapshots on), and a part of the conversation already summarised by a compaction cannot be cut back.

What the snapshots leave out is never put back or removed: the files git ignores, the usual heavy folders (`node_modules`, `.venv` and the like), and what your own `~/.kyro/settings.json` leaves out: `"snapshot_exclude": ["/uploads/", "*.iso"]` (patterns as in `.gitignore`; a folder named whole, such as `/uploads/` at the top, is not even looked through) and `"snapshot_max_file_mb": 8` (every file larger than 8 MB; one that was smaller in an earlier snapshot keeps its content from then). Both keep the snapshots of a folder with big uploads or downloads from growing with each turn.

## Keeping a note

A rewind usually follows an approach that did not work. Without a note, the model loses everything it found out after that point (the real cause of a bug, a command that failed and why) and may spend many tokens finding it again. With a note, it keeps the lesson without the wrong turn.

- **One call.** Before the rewind, Kyro asks the main model, as a compaction does, for a note on the part being removed: what was tried, what was learned and what failed, in at most about 300 words. The request is the conversation as it was last sent with the ask after it, so the server reads it from its cache; when that does not fit, the part being removed is sent as plain text. It waits its turn on a server that keeps one conversation at a time, and is not sent while the weekly limit is reached.
- **Progress.** The bar shows the call reading the conversation, thinking and writing the note, with its size so far.
- **The note.** Once written, the rewind happens as it would without one (the files go back when that was chosen) and the note goes in after the rewind point as Kyro's own note to the model. It is shown on screen too, set apart, and is saved with the session, so `kyro -c` keeps it.
- **Esc** while the note is written rewinds at once, without the note. If the note cannot be written (the server is down, the reply comes back empty, the model declines), Kyro rewinds without it and says why.
- **Typing meanwhile.** Messages sent while the note is written, and text typed but not yet sent, are not lost: once the rewind happens they go into the input box after your message.
