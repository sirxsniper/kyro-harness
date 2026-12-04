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
- `/bench` runs, and the judge that scores them, always use the models' defaults, so their scores compare whatever you chose for the conversation.

## On the status bar

The status bar shows a switch only when it differs from normal:

- **ULTRACODE** in purple, with a small wave beside it in Kyro's warm to cool colours that moves the whole time it is on. A narrow window shows a shorter wave.
- **▲ UNCENSORED** in amber, the whole time the filter is off, so it is never left off by mistake.

Click a chip in the full window to turn that option off: Ultracode goes off, the filter comes back on.

The context shows as a meter in the sidebar: what is used and the window, then blocks that shade from blue through cyan and amber to red on the way to the point where Kyro compacts, a white tick at that point, the percentage, and how much is left until compaction. Beside the sidebar the status bar leaves it out; in a narrow window, or on the classic screen, where there is no sidebar, the status bar shows the meter and the room left.

## One model loaded at a time

The console keeps one model loaded at a time and says which in its model list. Naming a model that is not loaded would load it in place of the one in use, so Kyro never sends a request that names one, whatever sends it: a turn, an agent, a workflow, a bench run or its judge, a summary, a side question, the picture description. It says so in one line, names the model that is loaded, and `/model` switches to it. The model picker shows the others as not loaded, and choosing one does not load it. Kyro reads the list again when it holds a request back, every 20 seconds while it is idle, and before any request once the list it has is more than 2 seconds old, so loading another model in the console while Kyro works is never undone by Kyro. It never asks the console to load a model.

When the console's engine is down, Kyro says `The Kyro engine is down; trying again in …` and tries again after 1, 3, 8 and 15 seconds, as for any server that is briefly away.
