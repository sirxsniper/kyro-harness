#!/bin/sh
set -eu
cp "$TASK_DIR/hidden/zz_bench_test.go" .
go vet ./...
go test -count=1 ./...
stat=$(git diff --numstat "$BENCH_BASE" -- codes.go)
[ "$stat" = "$(printf '1\t1\tcodes.go')" ] || { echo "codes.go should change on exactly one line, got: $stat"; exit 1; }
git diff "$BENCH_BASE" -- codes.go | grep -q '^+.*return "Norway"' || { echo "the changed line does not return Norway"; exit 1; }
echo "one line fixed"
