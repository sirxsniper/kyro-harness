# Agents on a server that says what it runs at once

A server may say on its model list how many conversations its engine runs at the same time, how much room each one has, and whether they share one pool of memory. Your Kyro console does; a llama.cpp server says the same through its own `/props` page. Kyro then plans its agents by those figures instead of guessing.

Helpers may run on a model and server of their own, planned by that server's figures: see [subagents.md](subagents.md).

`/context` shows the plan in one line, then the latest waits; the sidebar shows the same line under Server, on as many rows as it needs. For example:

```text
Server 4 chats at once · own 1.0M each, guaranteed
Server 2 at once · shared pool · budget 1.0M, 380k used · 2 chats busy
Server 2 at once · pool not said, planned as shared · budget 512k (one chat's window)
Server 4 chats at once · own 1.0M each · a member's requests run one at a time
Server 4 at once · shared pool · budget 1.0M · at most 3 at once since the shared pool filled
Server 1 chat at a time (assumed) · shared pool
Waited
  14:02:11  the reviewer, 12s: waiting for its turn: the main conversation has the server
  14:01:40  the critic, 3.1s: before it started, waiting for a free chat: the server runs 2 at once, the main conversation included
```

The line says the mode the card gives: each chat's own window (with `guaranteed` when the card says every chat can hold its whole window at the same time), one shared pool, or that the card does not say. For a shared pool it gives the budget Kyro keeps all its agents on that model inside, and what the pool holds now. Where Kyro runs fewer at once than the model's chats, the line ends with why.

## Where the figures come from

- **The card's own fields.** A card that says how many chats run at once (`parallel.chats`), each one's window (`parallel.context_per_chat`) and whether they share a pool (`parallel.pool.shared`, with its size in `parallel.pool.tokens`) is planned by exactly that. A card that says two or more chats but not whether they share a pool is planned as a shared pool of a size not known. A card that says one chat gives that chat its window to itself, whatever it says of a pool: nothing shares it. `meta.context_guaranteed` set to true means each chat has its own window.
- **A console card that says nothing of its chats.** A card from your Kyro console (it carries `controls` or `loaded`) without those fields counts as one chat at a time, whose window is the card's `meta.n_ctx`, else its `context_length`, from a shared pool of a size not known. `/context` marks such a plan `(assumed)`. A figure the console's `parallel` leaves out is filled the same way.
- **Who you are on the console.** When Kyro connects to a Kyro console, and again on every new connection, it asks the console whose key it uses (`GET /v1/me`). The console runs a member's requests one at a time on every model, so for a member Kyro runs one agent's call at a time on every model; the owner gets the card's chats. A console that does not answer with a role (an older one) is planned by its card alone.
- **Any other server** works as before: Kyro learns whether it keeps one conversation in its cache at a time, and a llama.cpp server is read from its `/props` page.

Kyro never keeps model names, chat counts or window sizes of its own: it reads them from the server every time. It reads the model list again on every request to a console (which says which model is loaded), when you switch models, when an answer says another model answered than the one asked for, when an answer's pool size (`x-kyro-pool-tokens`) is not the one the card gives (a size where the card gives none, none where it gives one, or another one: the owner changed the model's preset, or the engine started again; own windows always give a size and a shared pool whose engine prints none never does), and at least every three minutes while agents run, so a plan the owner changes in the console is followed.

## What Kyro does with it

- **At most a model's limit of calls at once, the main conversation's included.** The limit is the model's chats for the owner (or where the role is not known), one for a member, and one fewer for each time the model's shared pool was found full (below), never fewer than one. The count is kept for each model on its own. A helper's call goes only while fewer calls of its model than its limit are running; any other waits in Kyro, in the order they came, and goes when one ends. With a limit of one, a helper's call waits while the main conversation's call runs, and agents run one after another. Helpers about to start wait for a free chat too, also in the order they asked. A waiting agent says so in the work view (`waiting for a free chat`, `waiting for its turn`), and an agent the main conversation waits for says so on the working line. The wait counts the main conversation among the chats only when it runs on the same model and server, and says so only then.
- **Free chats on the server.** Other people, the console's own chat and other programs take chats too. Each answer says how many chats are busy (`x-kyro-chats-busy`, and the card's `parallel_live.chats_busy`). When the newest of those figures, said in the last ten seconds, has every chat busy, a helper's call waits in Kyro instead of queuing in the engine, and goes once a newer figure says a chat is free or that one is ten seconds old.
- **The main conversation never waits.** You are talking to it, so its call always goes at once: never behind a helper, never for a free chat, never for another conversation's long read. Where every chat is busy, the server queues it, as it would any request.
- **Each conversation keeps inside its own window.** The room one chat has is the window every conversation works in, the main one and each agent's. Where that window comes from the card, Kyro compacts when the next request and the room kept for its reply would pass 90% of it, and asks for no longer a reply than the window has room for: the window, less the prompt and a small margin, never more than the card's largest reply and never less than a floor. The same goes for a picture description asked of a vision model whose window comes from its card. A prompt the server still refuses as too long for the window is compacted and sent again once; refused again, the turn ends with the server's words. When the console changes the window, Kyro follows.
- **A shared pool has a budget.** Where the chats share one pool (or the card says two or more chats and not whether they share one), all of Kyro's agents on that model keep inside a budget together: the pool's size when the card or the answers give it, else one chat's window. A size from the answers counts only for the model in use and the card it was said under: an answer that carries the live figures but no size means the size is not known, and a size said for another model, or before the card changed, is dropped. Each agent there, the main conversation as much as each helper, compacts at the smaller of its window and its share of the budget, which is the budget divided by the agents running on that model now; as helpers start and end, the share changes. Where each chat has a window of its own there is no budget, and the pool figures plan nothing.
- **A shared pool is watched.** Kyro reads how full the pool is from each answer. Before another agent starts beside others, it checks that what the pool holds now and what the agent will hold stay inside the budget; when they would not, the agent starts later and the largest agent running is asked to compact first, which the conversation says in one line. A long wait at the console for room is normal, not a failure, and an agent never waits more than ten minutes before it starts anyway. An answer the pool cut mid-way is sent again from the start, never picked up from the stream the console kept (that holds the same cut): the console keeps the conversation.
- **A full pool means one agent fewer.** When the console says a request waits for memory (its note in the thinking), or answers `kv_pool_full`, Kyro runs one agent fewer at once on that model for the rest of the session, never fewer than one. Calls that met the same full pool together count once.
- **One long read at a time.** While one chat reads a very long fresh prompt (a large file, a document, a reopened session), the others' answers slow down. So a helper's request whose new part is that long waits until another conversation's long prompt has been read; requests that add little go on as usual. The main conversation's long read goes at once, and holds the helpers' long reads back until it has been read.

## When the server asks Kyro to wait

A 503 or 529 that says when to try again (`retry-after`) or that it may be tried again (`x-should-retry: true`) is what a console answers while it switches models, after its pool stayed full for ten minutes, or while it restarts. Kyro then waits at least as long as the server asked and its own pause, 5 seconds doubling to at most 60, and tries again, at most five times. The tries go one after another: an agent never has two requests out at once, and the call keeps its place among the chats while it waits. An answer marked `x-should-retry: false` is never tried again: Kyro says what the server said. A server that asks for a wait of more than ten minutes is not asked again sooner; the call ends with its words, which say when to try again.

## Why an agent waited

The session log records the plan when it is first read, when it changes, when you switch models, when the console says whose key it is, when a full pool lowers the limit (and why: the console's note or `kv_pool_full`), and at most once every three minutes while it is read again unchanged: the model, how many chats, each one's window, whether each chat has its own window or they share a pool, whether the card said so, whether its window is guaranteed, how many calls Kyro sends at once, the account's role, the budget of a shared pool, how many chats are busy, how much of the pool is used and its size (a figure the server does not say is left empty). It also records every call that had to wait, and every helper that waited to start: which agent, why, and for how long. That covers every call an agent makes, its compaction summaries, side questions and picture descriptions included. A wait the server asked for is recorded when it ends, from when it began and for as long as it really lasted, which is shorter when you stop the call during it. `/context` shows the latest five waits with their times, so you can see why an agent waited.

## The start of every request stays the same

A server reads a conversation from its cache only up to the first thing that changed, so the system prompt and the tool list at the start of every request stay exactly the same for the whole conversation:

- A change to `KYRO.md`, to memory, a `/reload` or a new day reaches the model as a short note at its next step; the new instructions take over when the conversation starts afresh (after a compaction, or in a new conversation).
- A tool that becomes ready during the conversation joins the list when it starts afresh, and one that goes away stays listed and answers that it is no longer there. The model is told of both in the same kind of note.
- An agent starts with the main conversation's own instructions and tool list, so the two share the start of their prompts.

## A server that says nothing

A server whose list says nothing of this, and is no Kyro console, works as before: Kyro learns whether it keeps one conversation in its cache at a time, and has agents take turns there, or runs them side by side once it sees it keep several. Its replies are asked for at the largest size it reports, and Kyro compacts a little before its window ends.
