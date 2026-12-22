#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged data/invoices.csv
go_hidden
go test -count=1 -timeout 90s ./... >"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
go_tests_catch "the new test passes without the fix"
finish "no report changes another"
