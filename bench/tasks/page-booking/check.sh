#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged content docs
js_hidden page.js
node --test test/ >"$RUN_DIR/own.log" 2>&1 || node --test >"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
finish "the page has everything on it, built as all pages are"
