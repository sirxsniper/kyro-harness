# Searching file contents

`grep_search` finds text in the project's files and gives each hit with its line number, grouped by file. It uses ripgrep when it is installed and Kyro's own search otherwise; both skip hidden folders such as `.kyro`, and git-ignored files, unless `path` names them.

| Parameter | What it does |
| --- | --- |
| `pattern` | What to find: an RE2 regex (no lookaround or backreferences), or plain text with `literal`. |
| `path` | A file or folder to search; the project by default. |
| `glob` | Only files matching it, such as `*.go`. |
| `limit` | The most hits, 100 by default; the lines around them do not count. |
| `literal` | `true` searches for the pattern as plain text, so `a.b(` finds exactly that, with no escaping. |
| `case` | `smart` (the default) ignores capitals unless the pattern has one; `sensitive` always tells capitals from small letters; `insensitive` never does. |
| `context` | Lines to show before and after each hit, 0 to 5 (0 by default). |

## A pattern that is not a valid regex

Code searched for as it is written, such as `foo(` or `a[i`, is not a valid regex. Rather than failing, Kyro searches for it as plain text and says so at the top of the result, so a search for code does not cost a step.

## Lines around a hit

With `context`, a hit keeps its colon and the lines around it a dash, and `--` marks a gap between groups of lines in one file:

```text
internal/app/run.go
  41- 	cfg := load()
  42: 	if err := start(cfg); err != nil {
  43- 		return err
  --
  97: 	start(nil)
```
