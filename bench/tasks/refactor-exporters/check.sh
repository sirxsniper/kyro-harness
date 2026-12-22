#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged ledger/model.py ledger/cli.py samples
[ -f ledger/formatting.py ] || no "there is no ledger/formatting.py"
[ "$bad" = 1 ] || py_hidden hidden_test.py
python3 -m unittest discover -s tests >"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
grep -rlq "formatting" tests || no "formatting.py has no tests"
finish "one place for formatting, and the same bytes"
