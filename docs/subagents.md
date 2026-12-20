# Subagents on their own model and server

Every helper Kyro starts (the explorer, the reviewer, the critic, the builder, the judge of a `/bench` run, and your own agents) runs on the **subagent model**. By default that is the main model. It can be any model on any server you have connected, so the main conversation can run on one machine while the helpers run side by side on another.

## Choosing it

- **`/model`**: pick a model, then **Use for the main conversation** or **Use for subagents** (and **Use as the vision model** for a model that can see).
- **`/model subagents`**, or **/settings → Subagent model**: the list of models with **Same as main** first.
- **`kyro --sub-model server/model`**: the subagent model for this run only, never saved. A model name alone is taken on the main model's server: the one `--model` names, when it is given.

A choice takes effect at once: Kyro connects the model in the background, as it does the vision model, and says where helpers run now. Helpers that start after it use it; the ones already running finish on the model they started on. The choice is saved in `subagent_model` in `~/.kyro/settings.json`.

An agent of your own can name a model in its file (`model: spark/qwen3-30b`); it then runs on that one, whatever the subagent model is. A model name alone there is taken on the main model's server as the agent starts, so after `/model` moves the conversation to another server, the agent runs there too. See the create-agent skill for the file.

## How many at once

How many helpers run at once follows the subagent model's own server:

- its card's `parallel.chats` on a Kyro console, or `n_parallel` from `/props` on a llama.cpp server, as [parallel-agents.md](parallel-agents.md) describes, counted on **that** server;
- the main conversation counts as one of them only when the helpers share its model and server;
- a server that says nothing runs two at once.

**/settings → Subagents at once** is **Automatic** by default and shows the figure it comes to now. A number there (or `/agents 1` to `8`) is an upper limit you may set lower; a number saved before the limit became automatic keeps working as one. `/agents auto` goes back to automatic, `/agents 0` turns subagents off, and `kyro --agents <n>` sets a limit for one run.

## On the Kyro console

When helpers run on a model of a server added as Kyro (signed in with your Kyro account, or with a Kyro API key), the number is the console's, not yours: the model's chats as its card gives them (`parallel.chats`), less the one the main conversation uses when it runs on the same model, which on a console that loads one model at a time it always does.

| Model | Chats | Subagents |
|---|---|---|
| Velo | 4 | 3 |
| Kyro | 2 | 1 |
| Lyra | 2 | 1 |
| Nova | 1 | none |
| Kryo | 1 | none |

- With none, no subagent starts: the main agent does the work itself and keeps its steps in a to-do list, and a workflow runs its steps alone. The model is told so once in the conversation, and again if the figure changes.
- A member's requests run one at a time on every model, so a member has none.
- When the console's shared pool fills, Kyro runs one chat fewer on the model, and the figure follows.
- `/agents`, **/settings → Subagents at once**, the sidebar and `/context` say the number and where it comes from (`3 at once · set by the Kyro console`). `/agents 2`, `/agents 0` and `kyro --agents` do not change it there; your limit is kept for other servers.
- With a subagent model on another server, the setting works there as before.

`/model` shows each model's figure in its row, so you see what a pick means before you make it.

## Where you see it

The sidebar and `/context` say where helpers run and how many at once:

```text
Subagents spark · qwen3-30b · 4 at once
Subagents same as main · 1 at a time
Subagents same as main for now, spark does not answer · 2 at once
Subagents 3 at once · Kyro console
```

`/agents` says the same, with the limit you set.

## Per server, as for the main model

Each helper's requests go to its own model's server with what the main model's would carry there: the guard that never names a model the server has not loaded, the session's reasoning level as picked (none when none was), the switches you chose for that server, and the conversation's own id. Its waits and that server's plan go to the session log, as the main model's do.

## When the server is down

Before each helper starts, Kyro asks its model's server for its model list. When the server does not answer, or does not have the model loaded, the helper runs on the main model instead, and the conversation says so in one plain line, once:

```text
Helpers run on the main model for now: spark does not answer.
```

The next helper tries the subagent model again; once it answers, helpers go back to it, and the conversation says that too. A model chosen while its server was down is connected the same way, when a helper starts. The session log records each change of the subagent model (`subagent_model`) and each time helpers fell back or went back (`helper_model`).
