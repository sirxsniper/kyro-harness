---
description: Write KYRO.md for this project
usage: [anything KYRO.md must say] · empty: from the project itself
tools: [read_file, glob, grep_search, repo_map, "run_shell_command:git", "run_shell_command:ls", write_file, edit, verify]
---
Write or update KYRO.md at the project root so a new session can start work quickly. $ARGUMENTS

Include, briefly:
- What the project is, in two sentences.
- How to build, run and test it (exact commands).
- A "## Checks" list: one command per line starting with "- ", the commands verify should run.
- The folder layout that matters, and code conventions you can see.
- Anything surprising a newcomer would trip over.
Kyro reads a CLAUDE.md only while there is no KYRO.md or AGENTS.md: if there is one, carry over what still holds, for KYRO.md takes its place.
Do not invent anything; read the files. Keep it under 80 lines.

Done when KYRO.md is written and verify, called with the commands of your Checks list as its checks, passes, or says which check cannot run here and why.
