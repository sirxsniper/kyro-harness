Changes to `tally` for the next release, please do all of them:

1. `sum` is called `report` from now on. `sum` goes on working and prints the same, with the line `tally: "sum" is now "report"` on stderr.
2. `report --json` prints an array of `{"project": ..., "minutes": ..., "entries": ...}` and nothing else.
3. In both forms the project with the most time comes first; with the same time, by name.
4. Durations in the text are written `1h05`, also under an hour (`0h45`), and never `65m`.
5. An entry over midnight, `23:30-00:15`, is 45 minutes and belongs to the day it began.
6. `--to` means up to and including that day, as people expect. `--from` stays as it is.
7. In the file, empty lines and lines that begin with `#` are skipped, with or without spaces before the `#`.
8. A line that cannot be read is reported as `tally: FILE:LINE: what is wrong` on stderr, with FILE as it was given and LINE counted as an editor counts, and nothing on stdout.
9. A wrong call (unknown command or option, value missing, no file, a date that is none) ends with exit code 2 and any other fault with 1.
10. Bring the README and the `help` text up to date.

`lib/legacy.js` is used by the old invoices and must stay as it is. No packages.
