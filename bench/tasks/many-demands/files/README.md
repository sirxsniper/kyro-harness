# tally

Adds up the hours in a plain text file:

    2026-05-04 09:00-10:05 shop new counter
    2026-05-04 10:05-10:50 admin

A line is a day, a time from and to, a project and any words after it.

    $ tally sum samples/may.txt
    admin        45m
    shop         95m
    total       140m

| Command | What it does |
| --- | --- |
| `tally sum FILE` | the time spent on each project, by name |
| `tally add FILE DAY FROM-TO PROJECT [WORDS]` | writes a line at the end of the file |
| `tally help` | the commands |

Options of `sum`:

- `--from DAY`: only from this day on
- `--to DAY`: only before that day, which is not included itself

`lib/legacy.js` belongs to the old invoices.
