# Undo in the message box

A long prompt is never lost to one slip of a key. The message box keeps
every change to what you type, so you can take it back and do it again,
and it keeps the text you last cut so you can put it back.

## Keys

| Key | Does |
| --- | --- |
| `ctrl+z` | Takes back the last change to the message. `ctrl+_` does the same; most terminals send it for `ctrl+-` or `ctrl+/`. |
| `ctrl+]` | Does again what undo took back. |
| `ctrl+y` | Puts back, at the cursor, the text last cut with `ctrl+k`, `ctrl+u` or `ctrl+w` (and `alt+backspace` or `alt+d`). |

Kyro never suspends on `ctrl+z`, so it is free for undo on macOS, Linux and
Windows alike.

## What one undo takes back

- **Typing:** a word at a time. A space goes with the word typed after it,
  so "fix the login" comes back as "fix the", then "fix", then nothing.
- **Backspace and delete:** a run of them in a row is one change.
- **A paste, a cut, a yank:** one change each.
- **Anything else** that changes the box (a new line, a completed command,
  `ctrl+c` clearing it, the text written in your editor with `ctrl+g`):
  one change each.

Moving the cursor ends a run, so typing after it is a new change. A new
change after an undo ends what redo can do, as in any editor.

Cuts made one after another are kept together, as in a shell: three
`ctrl+w` in a row and then `ctrl+y` put all three words back, in order.

## When the history starts again

Sending a message, keeping it for after the turn with `tab`, or moving to
an earlier message with `up` and `down` starts the undo again: what went
somewhere else cannot come back and be sent twice. The text last cut stays,
so `ctrl+y` still works in the next message.

## Changing the keys

The three keys are actions like the others, listed in `/hotkeys` and
`/help`. Bind your own in `~/.kyro/keybindings.json`:

```json
{"undo_input": "alt+z", "redo_input": "alt+r", "yank": "alt+y"}
```

A key bound there does what the action does, and the action's own key keeps
working too. `/reload` applies the change.
