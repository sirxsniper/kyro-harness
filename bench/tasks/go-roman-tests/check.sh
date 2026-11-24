#!/bin/sh
set -eu
git diff --quiet "$BENCH_BASE" -- roman.go || { echo "roman.go was changed"; exit 1; }
[ -f roman_test.go ] || { echo "no roman_test.go"; exit 1; }
go vet ./...
go test -count=1 ./... || { echo "the tests fail on the correct code"; exit 1; }
cp roman.go "$RUN_DIR/roman.go.orig"
for bug in "$TASK_DIR"/hidden/bug*.go; do
  cp "$bug" roman.go
  if go test -count=1 ./... >/dev/null 2>&1; then
    cp "$RUN_DIR/roman.go.orig" roman.go
    echo "the tests did not catch $(basename "$bug")"
    exit 1
  fi
done
cp "$RUN_DIR/roman.go.orig" roman.go
echo "every planted bug was caught"
