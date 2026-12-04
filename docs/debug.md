# /debug: a bug report in one command

When something on the screen looks wrong, type `/debug`. Kyro saves what is
needed to rebuild the glitch as a test, in a new folder under its own home,
and prints the folder:

```
~/.kyro/debug/2026-12-04-153012/
```

(`$KYRO_HOME/debug/...` when `KYRO_HOME` is set; on Windows,
`%USERPROFILE%\.kyro\debug\...`.) Nothing is written to the project.

## What is saved

| File | Holds |
| --- | --- |
| `frame.ans` | The exact last frame the screen drew, with its escape codes. `cat` it in a terminal of the same size to see it again. |
| `frame.txt` | The same frame without colours, to read or paste. |
| `info.json` | Kyro's version, the system and processor, the window's width and height, the screen (full or classic, and whether the work view was open), the theme, how many colours Kyro draws with and why, whether the background is dark, and the terminal's own variables: `TERM`, `COLORTERM`, `TERM_PROGRAM`, `TERM_PROGRAM_VERSION`, `LC_TERMINAL`, `WT_SESSION`, `TMUX`, `NO_COLOR`, `LANG` and the like. Only those are read, never the whole environment. |
| `conversation.json` | The conversation as Kyro holds it, every message and tool call. |
| `settings.json` | Your settings, without any key. |

A second `/debug` in the same second gets a folder of its own (`-2` after
the name).

## No keys, tokens or passwords

The report is meant to be shared, so nothing secret goes in:

- A password or key you typed into the chat is already kept out of it and
  stays its name (`$KYRO_SECRET_1`).
- Anything else in the frame, the conversation or the settings that looks
  like a key, a token or a password (`sk-...`, `ghp_...`, `password: ...`,
  `API_KEY=...`, a private key block, a login in an address) is written as
  `[hidden]`. A key too long for its row is hidden on every row it goes on
  over.
- In the settings, every value of an MCP server's environment and headers,
  the login and query values of each address, the path of an MCP server's
  address (`https://mcp.example.com/[hidden]`, as some carry their key
  there), and the value after a flag such as `--token` or `--api-key` in a
  command are written as `[hidden]`. Those values that name or look like a
  key, and an MCP address with a path, are hidden in the frame and the
  conversation too; ordinary ones such as `LOG_LEVEL=debug` are left there
  as they are.
  The names of the variables and key store entries your keys are read from
  stay, as they hold no key.
- The value of each server's key variable is looked up only to hide it
  wherever it appears. Keys in the system key store are never read.

The folder and its files are readable only by you on macOS and Linux.
