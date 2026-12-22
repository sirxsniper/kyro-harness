#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged docs src/storage
js_hidden autosave.js
node --test test/ >"$RUN_DIR/own.log" 2>&1 || node --test >"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
[ "$(grep -rhE "^ *(test|it)\(" test | wc -l)" -gt 7 ] || no "no test was added"
finish "autosave keeps its promises"
