# File lists in compaction summaries

When Kyro compacts the conversation, the summary the model writes is followed by two lists that Kyro writes itself from the tool calls in the part summarised:

```text
[Files changed in the summarised part, the latest last]
internal/tools/files.go
docs/picture-size.md

[Files read in the summarised part, the latest last]
README.md
internal/agent/compact.go
```

They sit with the task list, workflow and goal that are added after every summary, so a long session keeps track of every file it touched however many times it is compacted, rather than relying on the model to remember them.

## What is listed

- **Files changed:** each file `write_file` or `edit` changed.
- **Files read:** each file `read_file` read, pictures included, unless it was changed too: a file changed is listed as changed only.
- A call made under a familiar name the tool is known by elsewhere, such as `read`, `str_replace` or `create_file`, is listed as the tool it ran.
- A call that failed or was refused, a call that never ran, and a folder `read_file` listed are left out.
- Paths inside the project are relative to it; others are written in full.
- The latest file touched comes last. The lists of the summary being replaced are carried into the next one, so they build up across compactions.

Changes made by shell commands are not listed: only the file tools are followed exactly.

## Very long lists

Each list names its latest 150 files. Earlier ones are counted on a line of their own, for example `(12 earlier not listed)`, and the count carries over too.

After a restart Kyro no longer knows which calls of the conversation failed: those calls count unless their result says they never ran.
