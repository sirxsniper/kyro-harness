#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged config data docs
py_hidden hidden_test.py
python3 -m unittest discover -s tests >"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
[ "$(grep -rhE '^ +def test' tests | wc -l)" -gt 9 ] || no "no test was added"
finish "a setting of 0, false or nothing counts everywhere"
