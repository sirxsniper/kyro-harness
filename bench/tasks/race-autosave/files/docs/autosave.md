# What autosave promises

1. The text of the last `edit` of a note is what is stored in the end, however long each write takes and in whatever order writes finish.
2. For one note, one write is under way at a time and one text waits. A newer text takes the place of the waiting one, which is then never written: ten quick edits are two writes.
3. `edit` resolves once its text, or a newer one of the same note, is stored.
4. `edit` rejects when the write that should have stored its text fails. That does not stop later ones.
5. A slow note does not hold up another.
6. The status is `saving` as long as something is under way or waiting, `saved` once the last text is stored, and `failed` when the last write failed. `onStatus` hears of a change of status, not of every write.
7. `flush` resolves when nothing is under way or waiting any more, whether the writes worked or not.
8. `rename` moves the note with its last text. Nothing is left under the old name.
