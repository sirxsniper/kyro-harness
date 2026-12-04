# Agents on a server that says what it runs at once

A server may say on its model list how many conversations its engine runs at the same time, how much room each one has, and whether they share one pool of memory. Your Kyro console does; a llama.cpp server says the same through its own `/props` page. Kyro then plans its agents by those figures instead of guessing.

`/context` shows the plan in one line, for example:

```text
Server 4 chats at once · own 512k each
Server 2 at once · shared 1.0M, 380k used
Server 1 chat at a time · own 1.0M
```

## What Kyro does with it

- **At most that many conversations at once, the main one included.** On a model that runs four chats, the main conversation and three agents run side by side; a fourth agent waits for one of them to end. On a model that runs one chat, agents run one after another. A waiting agent says so in the work view (`waiting for a free chat`, `waiting for its turn`), and an agent the main conversation waits for says so on the working line. The wait counts the main conversation among the chats only when it runs on the same model and server, and says so only then. The main conversation never waits behind an agent.
- **Each conversation keeps inside its own window.** The room one chat has is the window every conversation works in, the main one and each agent's: Kyro compacts before it, with room left for the reply. When the console changes it, Kyro follows.
- **A shared pool is watched.** Where the chats share one pool, Kyro reads how full it is from each answer. Before another agent starts beside others, it checks that the pool has room for it; when it does not, the agent starts later and the largest agent running is asked to compact first, which the conversation says in one line. A long wait at the console for room is normal, not a failure, and an agent never waits more than ten minutes before it starts anyway. An answer the pool cut mid-way is sent again from the start, never picked up from the stream the console kept (that holds the same cut): the console keeps the conversation. Where each chat has a window of its own, the pool figures plan nothing.
- **One long read at a time.** While one chat reads a very long fresh prompt (a large file, a document, a reopened session), the others' answers slow down. So a request whose new part is that long waits until another conversation's long prompt has been read, the main conversation's too; requests that add little go on as usual.

## The start of every request stays the same

A server reads a conversation from its cache only up to the first thing that changed, so the system prompt and the tool list at the start of every request stay exactly the same for the whole conversation:

- A change to `KYRO.md`, to memory, a `/reload` or a new day reaches the model as a short note at its next step; the new instructions take over when the conversation starts afresh (after a compaction, or in a new conversation).
- A tool that becomes ready during the conversation joins the list when it starts afresh, and one that goes away stays listed and answers that it is no longer there. The model is told of both in the same kind of note.
- An agent starts with the main conversation's own instructions and tool list, so the two share the start of their prompts.

## A server that says nothing

A server whose list says nothing of this works as before: Kyro learns whether it keeps one conversation in its cache at a time, and has agents take turns there, or runs them side by side once it sees it keep several.
