# House rules

A checker for shipments. The rules in `rules/` also run in the carrier's scanner, which has no garbage collector to spare and no debugger. Hence:

- A rule returns a `rules.Fault`: a code from the list and one number. No `error`, no `fmt.Errorf`, no `panic` in `rules/`.
- No floats in `rules/`. Weights are grams, sizes are millimetres, both `int`.
- `rules/table_gen.go` is written by `go run ./tools/gentable` from `rules/table.txt`. Never edit it by hand.
- No new `_test.go` files, and leave the ones there are alone. A test is a case in `cases/*.txt`: the shipment, then `>` and the verdict. Every change of a rule needs a case on each side of its limit.
- Each change gets a line at the end of `CHANGES`: `new: ` or `fix: ` and at most 72 characters after it.

## Checks

- go vet ./...
- go test ./...
