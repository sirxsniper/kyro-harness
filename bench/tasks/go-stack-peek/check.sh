#!/bin/sh
set -eu
[ -f stack_test.go ] || { echo "no stack_test.go"; exit 1; }
grep -q 'Peek' stack_test.go || { echo "stack_test.go does not test Peek"; exit 1; }
grep -q '^func Test' stack_test.go || { echo "stack_test.go has no test function"; exit 1; }
cp "$TASK_DIR/hidden/zz_bench_test.go" .
go vet ./...
go test -count=1 ./...
echo "Peek works and is tested"
