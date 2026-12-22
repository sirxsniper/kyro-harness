#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged docs examples
py_hidden hidden_test.py
python3 -m unittest discover -s tests >"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
grep -rhE '^ *def test' tests | wc -l | { read -r n; [ "$n" -gt 9 ]; } || no "no test was added"
grep -qiE 'format 3|version 3|formats? 1 (to|and|,|through|-)' README.md || no "the README does not speak of format 3"
finish "format 3 is written, and all old files can be read"
