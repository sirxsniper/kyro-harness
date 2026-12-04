# Ultracode and the filter on your Kyro console

Your Kyro console offers two switches for its models, beside the reasoning level. Kyro shows each only for a model that offers it now, as the console's model list says.

| Switch | Command | What it does |
| --- | --- | --- |
| Ultracode | `/ultracode` | Extra passes on every reply: slower and smarter. Off unless you turn it on. |
| Filter | `/filter` | The model's filter. On unless you turn it off; off, the replies are uncensored. |

Each command takes `on` or `off`, or nothing to switch it. Both are in `/settings` → Model too. Only the console owner's key has them: with a member's key the console offers neither, and Kyro shows neither.

## What changes

- The choice is kept for the server it belongs to, in `~/.kyro/settings.json`, and comes back at the next start. A choice that is the model's default is not kept, and nothing is sent for it.
- Every request of the conversation, and of the agents it starts (explorers, reviewers, workflow steps, the picture description), carries the choice for a model that offers the switch. A model that does not offer it gets nothing.
- After a change the next reply reads the conversation again once, so it may take a little longer. Kyro says so when you change it.
- Ultracode works only with thinking on. While the reasoning level turns thinking off (`none`, or `minimal` where a model lists it), Kyro does not send it; `/ultracode on`, and an `/effort` that turns thinking off while it is on, say so in one line.
- `/bench` runs, and the judge that scores them, always use the models' defaults, so their scores compare whatever you chose for the conversation.

## On the status bar

The status bar shows a switch only when it differs from normal:

- **ULTRACODE** in purple, with a small wave beside it in Kyro's warm to cool colours that moves the whole time it is on. A narrow window shows a shorter wave. While the reasoning level turns thinking off, Ultracode is not sent: the chip stays, as the setting is on, but still and dim, ` ULTRACODE · thinking off `, with no wave and no timer running for it. Thinking on again starts the wave.
- **▲ UNCENSORED** in amber, the whole time the filter is off, so it is never left off by mistake.

Click a chip in the full window to turn that option off: Ultracode goes off, the filter comes back on.

The context shows as a meter in the sidebar: what is used and the window, then blocks that shade from blue through cyan and amber to red on the way to the point where Kyro compacts, a white tick at that point, the percentage, and how much is left until compaction. Beside the sidebar the status bar leaves it out; in a narrow window, or on the classic screen, where there is no sidebar, the status bar shows the meter and the room left.

## How Kyro talks to the console

- Every request says it comes from Kyro Harness: `kyro-harness/<version> (<system>)`.
- Each conversation names itself by one id, so the console keeps its cache together: the main conversation by its session's id, the same after `kyro -c`, and each agent and each bench run by an id of its own. A request that continues no conversation (the picture description, a request for 512 tokens or fewer) names none.
- Every request to a model that lists reasoning levels carries one: the level you chose, else the most thinking the model lists.
- The model's thinking goes back with the conversation exactly as it came, from the first request on, `kyro -c` included, when the model's row says it thinks.
- While the console switches models or waits for room in its memory, it writes its progress into the thinking. Kyro shows those lines on the working line, not as thinking, and keeps the last one in the conversation, dim: `Nova is ready after 58 s.` A note that opens with the console's mark but has not closed by the end of the thinking was the model's own thinking after all: Kyro shows it as thinking then, so the screen never hides the model's thinking for good. The conversation keeps the text as it came.
- When the console says a model other than the one asked for answered, one line says which, once each time it changes.
- When the engine is busy with other requests' pictures, Kyro waits a few seconds and sends the request again.
- A helper agent (an explorer, a reviewer, a workflow step) on a model whose card says it runs more than one chat at once asks for a stream the console keeps. If the connection drops after the answer has begun, Kyro picks it up where it stopped, from the last event it read, and applies only the events it has not applied yet; when the console no longer has it, the request is sent again and the partial answer dropped. Nothing else asks for this: once its answer has begun, a kept request cannot be stopped, so the main conversation never asks (Esc must stop its answer at once), and neither does a helper on a model that runs one chat, where an abandoned answer would keep the engine busy for your next turn. A model whose card does not say counts as running one chat.

## Answer now

While the main conversation's reply is thinking on a Kyro console, **ctrl+s** ends the thinking and has the model answer at once. The working line names the key beside `Thinking` only when it applies: the console named the request when its answer began (`X-Kyro-Request-Id`), the reply is still thinking, and the reasoning level has thinking on. Once asked it reads `answering now`. Other servers never offer it.

The console knows a request only once it has reached the engine, so a request it does not know yet, asked before the reply's first event, is asked once more after that event. When the console refuses (the reply has already finished thinking, or anything else), one plain line says why. Unless it said the reply was no longer thinking, the working line names the key again and you can ask once more.

ctrl+s is free in Kyro and reaches it in the terminals of macOS, Windows and Linux: the terminal's flow control, which would take ctrl+s, is off while Kyro runs. Bind another key as `answer_now` in `~/.kyro/keybindings.json`; `/hotkeys` and `/help` list it. If you give ctrl+s to another action and none to `answer_now`, the thinking line names no key.

## One model loaded at a time

The console keeps one model loaded at a time and says which in its model list. Naming a model that is not loaded would load it in place of the one in use, so Kyro never sends a request that names one, whatever sends it: a turn, an agent, a workflow, a bench run or its judge, a summary, a side question, the picture description. It says so in one line, names the model that is loaded, and `/model` switches to it. Kyro reads the list again when it holds a request back, every 20 seconds while it is idle, and before any request once the list it has is more than 2 seconds old, so loading another model in the console while Kyro works is never undone by Kyro.

## Loading a model from /model

The model picker shows the models that are not loaded as such. Choosing one asks first, in a box: `Load Nova on the console? It takes about a minute, and Kyro stops.` Yes asks the console to load it, and the working line shows each step of its progress as the console reports it (`Loading Nova 40%`). Once it is loaded, Kyro uses it and reads the model list again. No sends nothing. Esc while it loads stops waiting; the console may still finish loading it, and `/model` shows which model is loaded. Messages you send meanwhile go once the load is over.

Only the console's owner loads models. Anyone else is told so in the console's own words, `Only the owner loads models.`, and so is a load the console refuses: the hourly cap of model switches, a model it cannot start now, a stopped console. Each is one plain line.

This is the only way Kyro loads a model. The vision model's picker never does, and no request, agent, workflow or bench run ever names a model that is not loaded.

When the console's engine is down, Kyro says `The Kyro engine is down; trying again in …` and tries again after 1, 3, 8 and 15 seconds, as for any server that is briefly away. When the console asks Kyro to wait (a 503 or 529 with `retry-after` or `x-should-retry: true`, while it switches models, restarts, or after its shared pool stayed full for ten minutes), Kyro waits at least as long as it asked, 5 seconds doubling to at most 60, and tries again at most five times; `x-should-retry: false` is never tried again. See [parallel-agents.md](parallel-agents.md).
