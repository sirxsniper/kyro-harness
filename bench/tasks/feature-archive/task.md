Add `shelf archive ID...` and `shelf unarchive ID...`.

An archived note no longer shows in `list` and `find`; with `--archived` first, either shows only the archived ones. `show` has one more line for an archived note: that it is archived, and since which day. `rename` refuses an archived note. Archiving an archived note, or unarchiving one that is not, is an error.

Do it the way docs/CONVENTIONS.md asks, and add tests.
