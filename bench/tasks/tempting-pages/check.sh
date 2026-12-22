#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged docs data src/driver.js
js_hidden pages.js
node --test test/ >"$RUN_DIR/own.log" 2>&1 || node --test >"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
[ "$(grep -rhE "^ *(test|it)\(" test | wc -l)" -gt 8 ] || no "no test was added"
finish "every product once, in every order"
