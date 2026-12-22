---
name: create-agent
description: Create or change one of the user's own agents, a Markdown file Kyro hands tasks to like the reviewer or critic. Use when the user asks for an agent, a specialist or a helper for a recurring kind of task.
---

# Creating a Kyro agent

An agent is a subagent with its own role: you hand it a task with the `agent` tool (role: its name) and it works with a clean context and reports back. Kyro lists the user's agents with their descriptions in your instructions.

## Where it goes

- `.kyro/agents/<name>.md` in the project: an agent for this repository. Used once the folder is trusted.
- `~/.kyro/agents/<name>.md`: the user's own, in every project.

Pick the one the request implies; ask only when it is really unclear. The file name is the agent's name (one word, kebab-case); a project agent replaces the user's of the same name. The built-in names (reviewer, critic, explorer, builder) cannot be used. The user is asked before you write the file. `/reload` loads a new one.

## The file

```markdown
---
description: <what it does, and when to use it>
tools: read, glob, grep, shell
max_steps: 40
---
<its role: what it does, how it works, what its report holds>
```

- `description` (needed): the only thing you see of it before handing it a task, so say what it is for and when to use it, in one or two sentences.
- `tools` (optional): from read, glob, grep, shell, web, lsp, verify, try_checks, screenshot, browser, skill, and edit and write to let it change files. Without the line it has the read-only tools every subagent has. Give it only what its job needs.
- `max_steps` (optional): how many steps it may take before it must report, default 60, at most 200.
- `model` (optional): the model it runs on, as `/model` lists it (`server/model`, or the model alone on the main model's server as the agent starts). Without the line it runs on the subagent model, as every helper does. Add it only when the user asks for one.
- The body is its role, written to it: the goal, the order that matters, what to check, and exactly what its report must contain. It sees nothing of the conversation, only the task you give it, so the role must stand on its own.

## Example to adapt, not to copy

```markdown
---
description: Checks that every exported Go function has a doc comment and that comments match the code. Use after a change to the public API.
tools: read, glob, grep, lsp
max_steps: 30
---
You review Go doc comments. List the exported functions, types and methods in the packages named in your task (glob, grep_search for "^func [A-Z]"). For each: is there a doc comment, does it start with the name, does it say what the code does now? Report each problem as file:line, what is wrong, the comment it should have. End with "No problems" when there are none.
```
