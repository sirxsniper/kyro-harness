# The database

`src/driver.js` is the client of the database. It is shared with other teams: leave it as it is.

    await query({ where, orderBy, limit, offset })

- `orderBy`: a list of `[field, 'asc' | 'desc']`. The rows come in that order. Rows that are equal in all these fields come in any order, and in another one the next time: the servers behind the client take turns.
- `where`: a list of alternatives. Each is a list of conditions `[field, op, value]` that must all hold; `op` is `=`, `<`, `>`, `<=` or `>=`. A row is returned when one alternative holds. No `where` returns every row.
- `limit`, `offset`: as usual.

`id` is the only field that is different in every row.
