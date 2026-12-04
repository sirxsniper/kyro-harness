# Reasoning level of a reopened session

A session records its reasoning level in its log whenever it changes: with `/effort`, with Reasoning effort in `/settings`, or with `--effort` when the session stood at another level. `kyro -c` and `kyro --resume` (and `/resume`) reopen the session at the level it last recorded, so a session set to `xhigh` does not come back quietly at the default the next day.

When that level is not the saved default, Kyro says so in one line when the session opens:

```text
Reasoning effort: xhigh, as this session last used; new sessions use high.
```

## Details

- New sessions start at the saved default, as before; reopening a session never changes the saved default.
- A session that never changed its level reopens at the saved default.
- `--effort` wins: `kyro -c --effort max` goes on at `max`, and records it as the session's level.
- `/new` and `/fork` go on at the level in use, and the new session records it when it is not the saved default.
- The copy `kyro -c` makes of a session open in another Kyro window keeps the session's level.
- With `-p`, the line is written to stderr.
