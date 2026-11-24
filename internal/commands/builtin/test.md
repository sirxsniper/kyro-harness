---
description: Write and run tests
flow: tasks
---
Write tests for: $ARGUMENTS (default: the changes in this session).

1. Find how the project already tests things and follow the same style and folders.
2. Write tests for the main behaviour, the edge cases and every bug fixed in this session.
3. Prove each new test can fail: break the code briefly or reason it through, then put it back.
4. Run verify.

Done when the new tests pass, fail without the change, and verify passes.
