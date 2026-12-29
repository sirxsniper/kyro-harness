---
name: anti-slop-repo
description: >
  Review pass over a diff for leftovers that read as machine-written: comments that
  repeat the line below, wrappers called once, stray debug prints and TODO stubs,
  and README padding. Use for "clean up before commit" or "does this look
  AI-written".
---

# Anti-slop review

Run it on a diff, not a whole repository: by default `git diff origin/main...HEAD`.

1. List what you find, file by file, with the line.
2. Fix only what the user agrees to; never touch files outside the diff.

$1 is the base branch when the user gives one (pi passes it as the first argument).
