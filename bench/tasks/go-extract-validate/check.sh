#!/bin/sh
set -eu
[ -f validate.go ] || { echo "no validate.go"; exit 1; }
grep -q '^func validEmail(email string) bool' validate.go || { echo "validate.go has no func validEmail(email string) bool"; exit 1; }
for f in signup.go invite.go; do
  grep -q 'validEmail(' "$f" || { echo "$f does not call validEmail"; exit 1; }
  if grep -q '"@"' "$f"; then echo "$f still has its own copy of the check"; exit 1; fi
done
cp "$TASK_DIR/hidden/zz_bench_test.go" .
go vet ./...
go test -count=1 ./...
echo "one check, same behaviour"
