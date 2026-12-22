# tally

Adds up the hours in a plain text file:

    # May
    2026-05-04 09:00-10:05 shop new counter
    2026-05-04 10:05-10:50 admin

A line is a day, a time from and to, a project and any words after it. A time over midnight, `23:30-00:15`, belongs to the day it began. Empty lines and lines that begin with `#` are skipped.

    $ tally report samples/may.txt
    shop       1h35
    admin      0h45
    total      2h20

| Command | What it does |
| --- | --- |
| `tally report FILE` | the time spent on each project, the longest first (`sum` until version 3.1) |
| `tally add FILE DAY FROM-TO PROJECT [WORDS]` | writes a line at the end of the file |
| `tally help` | the commands |

Options of `report`:

- `--from DAY`: only from this day on
- `--to DAY`: only up to and including this day
- `--json`: an array of `{"project", "minutes", "entries"}`

A wrong call ends with exit code 2, any other fault with 1.

`lib/legacy.js` belongs to the old invoices.
