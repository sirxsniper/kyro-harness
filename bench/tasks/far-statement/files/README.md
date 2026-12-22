# ledger

Reports from the invoice list in `data/invoices.csv`.

    go run . overdue
    go run . statement ACME
    go run . largest 5
    go run . calendar
    go run . customers
    go run . batch overdue statement:ACME largest:5

`batch` reads the list once and prints several reports from it; an argument follows a colon. `--today 2026-03-31` before the command sets the day (default: today).

| Folder | What |
| --- | --- |
| `internal/invoice` | the invoice |
| `internal/store` | reads the list and keeps it |
| `internal/query` | picks, orders and cuts lists of invoices |
| `internal/report` | one file per report |
| `internal/format` | money, notes and columns |
| `internal/app` | the commands |
