#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged docs
go_hidden
go test -count=1 -timeout 90s ./... >"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
go_tests_catch "the added tests pass without the fix"
finish "no goroutine stays behind, and no message is lost"
