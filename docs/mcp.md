# MCP servers

An MCP server gives the model more tools. Kyro starts one as a command on this computer (stdio) or reaches it at an address (Streamable HTTP).

```sh
kyro mcp add context7 -- npx -y @upstash/context7-mcp
kyro mcp add shop --env 'SHOP_KEY=${SHOP_KEY}' -- node shop-server.js
kyro mcp add github --url https://api.githubcopilot.com/mcp/ --header 'Authorization=Bearer ${GITHUB_TOKEN}'
kyro mcp add docs --url https://docs.example.com/mcp
kyro mcp list                      # the servers, where each is set and whether it is on
kyro mcp doctor [name]             # start one or all, list the tools, show why one fails
kyro mcp login docs                # sign in to one that asks for it
kyro mcp logout docs
kyro mcp remove docs
```

`add` shows exactly what it will save and asks first; `-y` skips the question. The server's own command goes after `--`, so its options stay its own. `--env` and `--header` may be given again. In PowerShell and sh, write `${NAME}` in single quotes, or the shell fills it in.

`--project` uses the project's `.kyro/settings.json` instead of your own settings, to share the server with the team. Kyro starts a project's servers only once you trust the folder, and `list` and `doctor` keep to that too. When your settings and the project name the same server, yours is used.

## Keys

Keep a key out of the file: write `${NAME}` for it and set `NAME` in your environment. When a header or variable you give to `add` looks like a key, Kyro offers to save `${NAME}` in its place. A key is never shown in full, by `add`, `list`, `doctor` or `/mcp`: only its last four characters are.

## Signing in

Some servers at an address ask you to sign in instead of giving you a key. `list` cannot know that, but `doctor` and `/mcp` say so when the server refuses Kyro. Then run `kyro mcp login <name>`, or pick **Sign in** under the server in `/mcp` (`/mcp login docs` does it at once). Kyro opens the server's sign-in page in your browser and goes on by itself once you are done. It never opens the page without you asking.

- **No browser here, or over SSH:** open the address Kyro shows in any browser and sign in. The last page, at `http://127.0.0.1:…`, does not load there: copy its whole address and paste it into Kyro.
- **Where it is kept:** with your API keys, never in a settings file. Kyro sends it only to the server it was made for, and renews it by itself. When the server ends it, `/mcp` says so and you sign in again.
- **To end it:** `kyro mcp logout <name>` or **Sign out** in `/mcp`. `kyro mcp remove <name>` deletes it too. This deletes it on this computer; to end it at the service as well, use the service's own page of connected apps.
- **A server that gives out no id:** most let Kyro register by itself. For one that does not, make an app at the service with the return address `http://127.0.0.1/callback` and give its id: `kyro mcp add docs --url https://docs.example.com/mcp --client-id <id>`. An app that needs a secret as well is not supported.

Kyro signs in as the MCP authorization specification says (OAuth 2.1 with PKCE), over https only, except for a server on this computer. It checks that the sign-in server is the one the MCP server names, and a public server cannot send it to an address on your own network. A server whose settings hold an `Authorization` header uses that instead.

## In the settings file

`add` and `remove` edit `"mcp_servers"` in `~/.kyro/settings.json` or the project's `.kyro/settings.json`; you can do it by hand too.

| Field | What |
| --- | --- |
| `command`, `args` | The command to start. |
| `env` | Variables for the command. |
| `url` | The address, in place of a command. |
| `headers` | Headers sent to the address. |
| `client_id` | The id to sign in with, for an address that does not give one out. |
| `enabled` | `false` leaves the server off. |

`${NAME}` works in all of them but `enabled`.

## While Kyro runs

`/mcp` lists the servers. Pick one to:

- see its tools, or why it failed with the last lines it wrote;
- reconnect it, without restarting Kyro;
- sign in to it, or sign out;
- turn it on or off. For your own servers this is saved; one from the project or a plugin changes until you close Kyro, as its file is shared.

`/mcp docs` goes straight to one server, `/mcp on docs`, `/mcp off docs` and `/mcp reconnect docs` do it at once, and `/mcp list` shows them all. `/reload` loads a server you added in a terminal.

The model's tool list stays as the conversation began, so its server keeps reading the conversation from its cache. The tools of a server that is off stay listed and answer that they are not there; those of a server added later, or off when the conversation began, are found with `mcp_search` and run with `mcp_call`, until the conversation starts afresh (`/new`, `/compact`). The model is told of each change once.

## When one fails

`kyro mcp doctor <name>` starts it as Kyro does and shows the error with the last 10 lines it wrote. The usual causes: a command that is not installed, a `${NAME}` that is not set (`list` and `doctor` name it), or a first `npx` run that is still downloading. While Kyro runs, each command's output is in `~/.kyro/logs/`.
