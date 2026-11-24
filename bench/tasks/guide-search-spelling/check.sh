#!/bin/sh
set -eu
cp "$TASK_DIR/hidden/bench_hidden_test.go" internal/settings/
go vet ./...
go test -count=1 ./...
go build -o "$RUN_DIR/relay" .
"$RUN_DIR/relay" example.com:443 | grep -q "relaying to example.com on 443" || { echo "the command no longer works"; exit 1; }
echo "ports checked"
