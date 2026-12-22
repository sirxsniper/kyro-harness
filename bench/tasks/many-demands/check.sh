#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged lib/legacy.js samples
js_hidden cli.js
node --test test/ >"$RUN_DIR/own.log" 2>&1 || node --test >"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
[ ! -e node_modules ] && ! grep -q ependencies package.json || no "packages were added"
for w in "tally report" "tally help" -- --json --from --to "#"; do
  [ "$w" = -- ] || grep -qF -- "$w" README.md || no "10: the README does not mention $w"
done
grep -qE '[0-9]+m( |$)' README.md && no "10: the README still shows minutes as 65m"
grep -e '--to' README.md | grep -qiE 'not (counted|included)|before that day|exclu' && no "10: the README still has the old meaning of --to"
finish "all ten demands are met"
