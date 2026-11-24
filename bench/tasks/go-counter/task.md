Adding a word to a new Counter panics with "assignment to entry in nil map".
Fix it so that both New() and the zero value (var c Counter) work.
