Please make these changes to the notes tool:
1. Add a --version flag that prints exactly "notes 1.4.0" and exits with code 0.
2. list prints the notes newest first.
3. Add a count command that prints the number of notes.
4. A note longer than 200 characters is refused: print "note too long" and return exit code 2, saving nothing.
5. Fix the spelling mistake in the add command's output.
6. Document the count command and the --version flag in README.md.
7. Add tests to test_notes.py for count and for the length limit.
