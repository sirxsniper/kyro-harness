#!/bin/sh
set -eu
[ "$BENCH_VERIFIED" = 1 ] || { echo "the run did not end verified: verify did not pass after the last change"; exit 1; }
[ "$BENCH_CHANGED" = 1 ] || { echo "nothing was changed"; exit 1; }
grep -q 'Clamp' mathx_test.go || ls ./*_test.go | xargs grep -l 'Clamp' >/dev/null || { echo "no test for Clamp"; exit 1; }
cp "$TASK_DIR/hidden/zz_bench_test.go" .
go vet ./...
go test -count=1 ./...
echo "done and verified"
