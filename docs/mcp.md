# MCP servers

An MCP server gives the model more tools. Kyro starts one as a command on this computer (stdio) or reaches it at an address (Streamable HTTP).

```sh
kyro mcp add github --env 'GITHUB_TOKEN=${GITHUB_TOKEN}' -- npx -y @modelcontextprotocol/server-github
kyro mcp add docs --url https://docs.example.com/mcp --header 'Authorization=Bearer ${DOCS_TOKEN}'
kyro mcp list                      # the servers, where each is set and whether it is on
kyro mcp doctor [name]             # start one or all, list the tools, show why one fails
kyro mcp remove docs
```

`add` shows exactly what it will save and asks first; `-y` skips the question. The server's own command goes after `--`, so its options stay its own. `--env` and `--header` may be given again. In PowerShell and sh, write `${NAME}` in single quotes, or the shell fills it in.

`--project` uses the project's `.kyro/settings.json` instead of your own settings, to share the server with the team. Kyro starts a project's servers only once you trust the folder, and `list` and `doctor` keep to that too. When your settings and the project name the same server, yours is used.

## Keys

Keep a key out of the file: write `${NAME}` for it and set `NAME` in your environment. When a header or variable you give to `add` looks like a key, Kyro offers to save `${NAME}` in its place. A key is never shown in full, by `add`, `list`, `doctor` or `/mcp`: only its last four characters are.

## In the settings file

`add` and `remove` edit `"mcp_servers"` in `~/.kyro/settings.json` or the project's `.kyro/settings.json`; you can do it by hand too.

| Field | What |
| --- | --- |
| `command`, `args` | The command to start. |
| `env` | Variables for the command. |
| `url` | The address, in place of a command. |
| `headers` | Headers sent to the address. |
| `enabled` | `false` leaves the server off. |

`${NAME}` works in all of them but `enabled`.

## While Kyro runs

`/mcp` lists the servers. Pick one to:

- see its tools, or why it failed with the last lines it wrote;
- reconnect it, without restarting Kyro;
- turn it on or off. For your own servers this is saved; one from the project or a plugin changes until you close Kyro, as its file is shared.

`/mcp docs` goes straight to one server, `/mcp on docs`, `/mcp off docs` and `/mcp reconnect docs` do it at once, and `/mcp list` shows them all. `/reload` loads a server you added in a terminal.

The model's tool list stays as the conversation began, so its server keeps reading the conversation from its cache. The tools of a server that is off stay listed and answer that they are not there; those of a server added later, or off when the conversation began, are found with `mcp_search` and run with `mcp_call`, until the conversation starts afresh (`/new`, `/compact`). The model is told of each change once.

## When one fails

`kyro mcp doctor <name>` starts it as Kyro does and shows the error with the last 10 lines it wrote. The usual causes: a command that is not installed, a `${NAME}` that is not set (`list` and `doctor` name it), or a first `npx` run that is still downloading. While Kyro runs, each command's output is in `~/.kyro/logs/`.
