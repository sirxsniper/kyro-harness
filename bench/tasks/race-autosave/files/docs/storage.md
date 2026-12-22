# A storage

| Method | What it does |
| --- | --- |
| `write(id, text)` | resolves when the text is stored; it may take long, and two writes may finish in any order |
| `read(id)` | the text, or `null` |
| `move(id, to)` | gives the note another id; rejects when there is none |

`src/storage/memory.js` is for tests, `src/storage/files.js` for the app. Partners bring their own, so these methods cannot change.
