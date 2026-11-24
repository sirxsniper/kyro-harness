#!/bin/sh
set -eu
if grep -nw 'Name' ./*.go; then echo "the old field name is still used"; exit 1; fi
if grep -n 'json:"name"' ./*.go; then echo "the old JSON key is still there"; exit 1; fi
cp "$TASK_DIR/hidden/zz_bench_test.go" .
go vet ./...
go test -count=1 ./...
echo "renamed everywhere"
