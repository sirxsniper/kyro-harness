# Using Anthropic

Kyro reaches Claude models through Anthropic's own Messages API, with Anthropic's Go SDK. Every other cloud provider speaks the OpenAI chat completions API; Anthropic does not need to.

## Connect

1. Make an API key in the Anthropic Console: [console.anthropic.com](https://console.anthropic.com), **API keys**.
2. In Kyro, `/connect` → **A cloud provider** → **Anthropic**, and paste the key in the masked field. It is kept in the system key store (macOS Keychain, Linux Secret Service, Windows Credential Manager, or `~/.kyro/keys.json` readable only by you), never in a settings file. `kyro setup` asks for it too, with nothing shown as you type it and only its last characters after.
3. Or set `ANTHROPIC_API_KEY` before you start Kyro: it is used and no copy is kept.

Kyro tests the key by listing the models it may use. A refused key, a key without access, too little credit or an overloaded service each reads as one plain line.

An address on `api.anthropic.com` typed under **Any server by address** (or in `kyro setup`) is connected as Anthropic too: the key is asked for in the same way, and `ANTHROPIC_API_KEY` is used when it is set. It is always reached over https, even when typed with `http://`, so the key never goes out in plain text.

A server added before Kyro spoke Anthropic's own API (saved as OpenAI-compatible, with the Anthropic preset or an address on `api.anthropic.com`) is moved over when the settings load; nothing needs doing.

Changing a server's address under **Servers and keys** works out again how it is reached, as for a server added at the new address: moved off `api.anthropic.com` (to an engine on your network, say), it is a server by address on the OpenAI chat completions API, whose calls take turns as a local engine's do; moved onto it, it is Anthropic's.

Kyro uses only the address the server was saved with, and its key from the key store or `ANTHROPIC_API_KEY`, as it was saved. It reads no other `ANTHROPIC_*` variable (`ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN` and the rest) and no Anthropic profile files.

## Models

The model list comes from Anthropic: every model the key may use, retired ones left out, each with its context window, its longest reply, whether it sees pictures and the reasoning levels it takes. Pick one with `/model`, or start with `kyro --model anthropic/claude-opus-5-5`. The status bar's context figure is measured against that window.

## Reasoning

Thinking is adaptive (the model decides how much it needs) and shown live as a summary. A reasoning level you pick (`/effort`, `/settings`, or `--effort`) is sent as the model's effort, from `low` to `max`, where the model takes it; with none picked, none is sent and the model's own default applies. On a model that lets thinking be turned off, the level `none` does that. Sampling settings are never sent.

Each reply's thinking is signed. Kyro keeps it with the reply, saves it in the session, and sends it back unchanged on every later call, `kyro -c` included. The session keeps the conversation exactly as it was sent, so `kyro -c` sends the same: the instructions it was sent with (the system prompt), the notes Kyro gave the model with a tool's result (what you wrote while it worked, a job that ended) and the pictures, which makes a session with pictures larger on disk. A session continued on a later day, or after your memory, instructions or a session start hook changed, still goes on with the instructions it was sent with: the model is told the new date and what changed in a note, and the new instructions take over at the next summary or new conversation. When the conversation before it has changed (a summary replaced older turns, a reload took tools away), Anthropic no longer accepts it: Kyro leaves it out from then on and carries on. A summary always leaves out the thinking of the turns it keeps word for word. A summary made in the middle of a tool round, while the model waits for its tools' results, takes that round in too, so no reply goes back without the thinking that made its calls: the next call is the summary with your request word for word. A session continued with `kyro -c`, or forked with `/fork`, lists the same MCP tools it listed before, and keeps its pictures even when some were sent while another model was in use, so the thinking stays valid. A helper agent started in a session continued on a later day is told the new date as well.

The next message Kyro suggests in the input box is taken out of the end of the reply. One the model wrote in front of a later piece of its thinking stays in the reply, since what came before signed thinking goes back unchanged; it is still offered.

## Tool calls

Tool calls stream as the model writes them, so a long file shows its progress at once. A call's input that is not valid JSON (a line break inside a string, a trailing comma) is mended and run, and goes back to the model as the input that ran, never as an empty one. An input that cannot be mended is not run: its result says so and gives the model what came, as Anthropic advises, and the model sends the call again. Claude's calls always come as tool calls of their own, so a tag such as `<tool_call>` or `<function=` in its words (when it works on a parser for a local model, say) is shown and kept as words, never taken for a call cut short.

What you type while Kyro works reaches the model as your own words, after the tools' results, never inside a tool's result, where the model would read it as a tool's output. Kyro's own notes go there too, each in a block of its own.

## Caching and tokens

The tools and instructions are cached, and so is the conversation up to its latest message, so each step of a long task reads what came before from the cache. A step with many calls, each after a note of the model's, gets cache points of its own in between, so the next step still finds the last one. The status bar's cache figure shows how much of the last prompt was.

Kyro shows tokens, not money. The tokens a call counts are what was read afresh, what was written to the cache and the reply; a prompt served from the cache again is not counted. Prices per token, and the lower price of cache reads, are on Anthropic's pricing page.

## When something goes wrong

- A rate limit (429) is tried again after the wait Anthropic asks for, in full, when that is a minute or less; an overloaded service (529), an internal error (500) or a dropped stream after 1, 3, 8 and 15 seconds, with a notice that says why. A rate limit, an overloaded service or an internal error that asks for a longer wait is not tried sooner, as such a try fails too: the request ends at once with a line that says when to try again, and a goal waits at least that long before its next try.
- A request too large for Anthropic (413), for example after many large pictures, is made smaller: Kyro summarises the conversation and tries the step once more. The organisation's monthly usage limit for its API tier (also a 429) is not tried again, as no wait clears it: Kyro says so in one line, and a goal pauses with that reason. It is raised under **Limits** in the Anthropic Console.
- A reply cut at the output limit is handled as for any server: Kyro tells the model and it carries on.
- A reply that stops because the conversation filled the context window (not the reply's own limit) is no output-limit cut: Kyro compacts the conversation at once, tells the model the window filled and lets it carry on, and asks again for a tool call the stop cut short. If it fills three times in a row even after compacting, the turn stops and says so, and a goal pauses.
- When the model declines a request, Kyro says so in one line with the reason Anthropic gives, keeps nothing of the reply and runs none of its tool calls. What was declined is never sent again, as Anthropic advises: when it was your message, it is taken out of the conversation and the session (so `kyro -c` leaves it out too) and offered back in the empty input box (tab writes it in) to rephrase; when it was the results of a step later in the turn, each tool call keeps a result that says it was left out (the calls did run), and you can rephrase what you asked or use `/rewind`. `kyro -p` then prints no reply, only that line on stderr, and exits with 5; `--output json`, `--output stream-json` and `--rpc` give no reply and the line as `refusal`. A side question (`/btw`) or a summary the model declines says the same line; a declined summary is not asked again another way, and the conversation stays as it was.
