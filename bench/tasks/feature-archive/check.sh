#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged docs/CONVENTIONS.md
go_hidden
go test -count=1 -timeout 90s ./... >"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
[ -z "$(gofmt -l . | tr -d '\r')" ] || no "not formatted with gofmt"
grep -rqi 'archive' --include='*_test.go' . || no "no test was added"
finish "archive and unarchive, as the conventions ask"
