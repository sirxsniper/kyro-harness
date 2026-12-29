# Tool calls, the same for every model

Kyro talks to every OpenAI-compatible server in the OpenAI format, and the Kyro console's engine turns each model's own tool format into it. So Kyro handles tool calls one way for every model: nothing depends on what the model is called.

## A reply with several calls

- A reply may hold several calls. Kyro runs every one, then sends one result per call, with the call's `tool_call_id`, in the order of the calls, right after the reply.
- A call you decline, one that fails, one a rule blocks, a question, or a call stopped with Esc still gets its result, saying what happened. A refusal or an error never drops the calls after it.
- A call that changes something, in a reply that ends on a question to you, waits for your approval (Bypass skips this prompt as it skips every tool prompt, and the call runs, counted as unasked).
- Calls next to each other that only look run side by side ([side-by-side.md](side-by-side.md)); their results still keep the order of the calls.
- Kyro never sends `parallel_tool_calls`, so a server never limits a reply to one call, and `tool_choice` is `auto` whenever tools are sent: the model decides, and Kyro never forces a call.
- No grammar or `response_format` of Kyro's own goes with the tools.

## The reply as it came

- A call streams in pieces, each with its index. Kyro collects every index, in order, whichever comes first and wherever the list starts.
- When a reply carries `tool_calls`, those are its calls, exactly: nothing is added or rewritten, and the reply goes back to the server with its words and its calls as they came, with the same ids. An id is made up only where the server sent none, and empty arguments read as `{}`.
- Only a reply with no `tool_calls` at all is read for calls written as text, in the XML tool-call format, in its words or at the end of its thinking. That is the same for every model, and never on a Kyro console (below).
- Whether the model's thinking goes back with the conversation follows what the server reports: a separate reasoning field in the stream, or the model's row saying it thinks or listing reasoning levels.

## The conversation

- Compaction, `/rewind`, a side question, a request the server declined and a reopened session (`kyro -c`) keep a reply with calls and all its results together, or leave them out together. A result never stays without its call, nor a call without its results, and ids never change.
- A reopened session whose last calls never finished gets a result for each saying it did not run, in the order of the calls.

## Checks before a call runs

On every server, each call is checked against its tool's own parameters before it runs. An unknown name, a required argument missing, an argument of another type, or one the tool's schema does not name where it allows no others, gets a result saying what was wrong, and the call does not run. Kyro first fits what it can: a familiar name for a tool or an argument, `"3"` for a number. An optional argument sent as `null` counts as not sent.

## Tool definitions

Every tool's parameters go as an object schema, `"type": "object"`, with `properties` a JSON object: the built-in tools, MCP tools, plugins and code mode. A schema whose properties are missing, null or a list is sent with `{}`, which servers need. An object inside the parameters that declares no properties (`"properties": {}`, or none at all), such as `mcp_call`'s `arguments`, is sent with `"additionalProperties": true` unless it says otherwise, so the engine lets the model write its keys. A schema that declares its properties is sent as it is.

## Memory and earlier sessions

- `memory` (in `save_memory`'s place) searches, saves, updates and forgets memory notes, and searches the machines
  Kyro worked on: `action` with `query`, `text`, `subject`, `kind`, `hosts`, `scope` or `id`. It never asks, in any
  mode. Calls written for `save_memory` (`fact`, `id`, `delete`) and the names other tools use (`memory_search` with
  a `query`, `remember` with a `text`) still work. A subagent can only search. See [memory.md](memory.md).
- `session_search` finds lines with all the query's words in earlier sessions: what was said, the commands run
  (`$ ssh …`) and host mode's machines (`host: …`). `scope: all` searches every project's newest 200 sessions. A
  password, key or token in a line it finds is shown as `[hidden]` (a command's as a machine's record keeps it).

## Kyro Cloud's tools

| Tool | What it does |
| --- | --- |
| `make_picture` | Makes a picture with Kyro Cloud, or changes 1 to 3 of yours; saved to `~/.kyro/media/<project>/` or `save_as`. |
| `retouch_picture` | Removes a picture's background, upscales it, restores faces, or animates a face (a GIF and a WebP). |
| `make_song` | Makes a song, with your lyrics or its own; `song_id` fetches one still being made. |

They are listed only while Kyro Cloud is on for your account, as a conversation starts, and never for subagents. Their results give the model the saved file's path, never the picture. See [kyro-cloud.md](kyro-cloud.md).

## Reasoning level

No level is sent unless you pick one, with `/effort`, `--effort` or `/settings`: the engine's default for each model applies, shown as `default (<level>)` where the model list gives it. A level you pick is sent as it is, never raised, lowered or renamed.

## On a Kyro console

Requests leave the reply the rest of the context. See [console.md](console.md#how-kyro-talks-to-the-console).

- A reply's calls run only when it finished with `finish_reason` `tool_calls`.
- A reply cut off at the output limit (`length`) has none of its calls run, a whole one before the cut included: the engine may close a cut call's JSON so it looks whole. The model is told and asked for them again in smaller pieces.
- A reply with calls that ended any other way (`stop`, or no reason) has a call that did not finish. None of its calls runs: each gets a result saying so, the model is told in one line to send them again, and you see one notice. Three such replies in a row stop the turn, as three replies cut off do.
- A call written as text, in the reply or the thinking (`<tool_call>`, `[TOOL_CALLS]`, `<atem:invoke`, DSML tags), is never run: it shows as text and stays in the conversation as it came. When a reply with no calls ends in one, one line says so and Kyro asks the model, once a turn, to send it as a tool call.
- On the week's last turn the console allows no calls: a call that comes all the same is not run, the reply is kept without it, and the turn ends.

Other servers keep the rest of this page as it is: calls that came with `stop` run, and a reply with no `tool_calls` is read for calls written as text, for a server without a tool parser.
