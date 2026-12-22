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

## A map of the code

`repo_map` gives the model a short map of the project: the files other code uses most, each with its main definitions as signatures and their line numbers. It is a tool and nothing else, so the start of the prompt stays the same whatever the project looks like, and the server's cache keeps working. `/repomap` shows you the same map; from the console page it answers there with text.

| Parameter | What it does |
| --- | --- |
| `focus` | A path, a word or a symbol to map around: where it is comes first, then the files that use it or that it uses. |
| `tokens` | About how long the map may be, 200 to 10000 tokens; 2000 by default. |

```text
Map of 1107 code files, the most used by other code first.

internal/tools/tool.go (used by 104 files)
  84: type Env struct
  367: type State struct
  675: func (s *State) Unverified() bool
  877: func errResult(format string, a ...any) Result
  … 71 more
```

- **Languages.** Go is read with Go's own parser. TypeScript, JavaScript, Python, Rust, C, C++, PHP, Java and C# are read with light patterns, so an unusual way to write a definition can be missed. Where a language server already runs, its list of symbols is used if it answers at once; the map never starts one.
- **Which files count.** A file scores by how many other files use the names it defines, so a common name such as `Close` counts little unless the file is named too. Tests and copies of other projects' code (`vendor`, `third_party` and the like) count for little.
- **What it leaves out.** Hidden and git-ignored files, as `grep_search` does; files that may hold secrets; and files a deny or ask rule for `read_file` or `grep_search` names, in every mode. The last line says how many, and never which.
- **Large projects.** It stops after 5000 code files or about ten seconds, and says so. What was read is kept while Kyro runs, and only files whose time or size changed are read again.
- **Host mode.** The map reads only the project on this computer, so it is refused while the work is on a host.
