# Codemode

Codemode gives the model one more tool, `codemode`, that runs a short JavaScript script. The script calls Kyro's read-only tools and returns one combined result, so ten reads and searches take one step of the model instead of ten. With one request slot on a local server, every step costs a full reply and its prefill: folding them into one can save minutes and context.

It is an experiment, off by default. Whether a model writes good scripts is not yet proven, so measure it with the bench before you leave it on.

## Turning it on

Add `"codemode": true` to your own settings, `~/.kyro/settings.json` (on Windows `%USERPROFILE%\.kyro\settings.json`, or under `KYRO_HOME` when it is set), and start Kyro again. Remove it, or set it to `false`, to turn it off. A project's `.kyro/settings.json` cannot turn it on. It is not in `/settings` while it is an experiment.

## What a script can do

```js
const hits = tools.grep_search({pattern: "TODO", glob: "*.go"});
const files = hits.split("\n").filter(l => l && !l.startsWith(" ")); // the file lines, not the hits
for (const f of files.slice(0, 5)) {
  text(f + ": " + tools.read_file({file_path: f, limit: 20}).split("\n").length + " lines");
}
return files.length + " files";
```

- `tools.read_file`, `tools.glob`, `tools.grep_search`, `tools.repo_map`, `tools.lsp`, `tools.web_search`, `tools.web_fetch` and `tools.session_search` take the tool's usual arguments as one object and return the tool's own text at once. A lone string fills the main argument: `tools.read_file("a.go")`; camelCase names (`tools.readFile`) work too. A call that fails throws an `Error` with the tool's message; `try` and `catch` keep going.
- `text(value)`, `console.log(...)`, `print(...)` and `return value` add to the result, in order. Strings show as they are, anything else as JSON. A script without `return` or `await` that showed nothing gives its last expression, as a console does; a script that uses `await` gives only what it returns.
- `await` and promises work (`await Promise.allSettled([...])`), though nothing needs them: calls return at once. `exit()` ends the script there, as completed.
- A Markdown code fence around the script is taken off.

A script cannot write files, run commands, start agents or reach the network or the file system except through those tools: the interpreter has no `require`, `fetch`, `process`, timers or modules. Calling any other tool fails with the reason.

## Checks

Every call a script makes goes through the same checks as a call from the model: the permission rules and mode, your deny rules, the tools a command or a subagent may use, and your `pre_tool` and `post_tool` hooks. A call that would need your approval (a secret file, the web in Ask mode) is refused inside the script, with the reason, and the model is told to make that call directly so you can answer it. The script never waits on a question. Passwords taken out of your messages are hidden in what the tools return before the script sees it.

Commands with their own list of tools allow codemode only when they list it, and each call inside it must be on the list too.

## Limits

| Limit | Value |
| --- | --- |
| Time, tool calls included | 2 minutes |
| Tool calls | 30 per script |
| Output the script may build | 1,000,000 characters |
| Memory the script may take | 256 MB |
| Output the model sees | 16,000 characters; the rest is kept whole in a file it can read |

Past a limit, the script stops (try and catch cannot keep it going) and the result says which limit. Esc stops a script as it stops any tool.

A built-in that would make one string, buffer or list past the memory limit in a single step, such as `'x'.repeat(1e12)`, `new ArrayBuffer(1e12)` or a `join` of one long string many times, throws a `RangeError` at once instead (a character counts two bytes), as an engine does past its own limits, so it cannot take Kyro down.

## The result

```text
Script completed: 6 tool calls in 0.4 s.
internal/agent/agent.go: 20 lines
...
```

A failed script gives one plain message with the line it failed on, then what it showed before it stopped:

```text
Script failed on line 3: Error: read_file: src/missing.go does not exist (2 tool calls in 0.1 s).
Output before it stopped:
...
```

On the screen, the tool shows as **Script**, and each call the script makes shows under it as it runs. Each call is kept in the session log as a `script_call` record.

## Measuring it

```text
kyro bench run --codemode
```

runs the bench with the tool given to the model. The report's first line says `codemode on`, with how many scripts ran and how many tool calls they made. Compare its steps, tokens, time and pass rate with a run without `--codemode`.

## Why JavaScript

The interpreter is goja, written in Go: it builds for Windows, macOS and Linux without anything else installed. Local models write JavaScript surely, and it is what codemode tools elsewhere use, so a model that has seen those writes scripts that work here. Starlark, the other choice, looks like Python but refuses f-strings, `try` and `import`, which models reach for at once, and it cannot catch a failed call.
