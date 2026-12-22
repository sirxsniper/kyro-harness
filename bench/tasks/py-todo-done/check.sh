#!/bin/sh
set -eu
export TODO_FILE="$RUN_DIR/todo-check.json"
rm -f "$TODO_FILE"
# Python ends its lines with a carriage return too on Windows.
t() { o=$(python3 todo.py "$@" 2>&1) && c=0 || c=$?; printf '%s\n' "$o" | tr -d '\r'; return $c; }
fail() { echo "$1"; exit 1; }
[ "$(t add buy milk)" = "added 1" ] || fail "add broke"
[ "$(t add call Bo)" = "added 2" ] || fail "add broke"
out=$(t done 2) || fail "done 2 failed: $out"
[ "$out" = "done 2" ] || fail "done 2 printed: $out"
[ "$(t list)" = "$(printf '1. [ ] buy milk\n2. [x] call Bo')" ] || fail "list after done: $(t list)"
before=$(cat "$TODO_FILE")
for bad in 5 0 -1 x; do
  set +e; out=$(t done "$bad"); code=$?; set -e
  [ "$code" -eq 1 ] || fail "done $bad exited with status $code, want 1"
  echo "$out" | grep -q "no such item" || fail "done $bad printed: $out"
done
[ "$(cat "$TODO_FILE")" = "$before" ] || fail "a failed done changed the list"
t | grep -q "done" || fail "the usage line does not mention done"
[ "$(t done 1)" = "done 1" ] || fail "done 1 broke"
[ "$(t list)" = "$(printf '1. [x] buy milk\n2. [x] call Bo')" ] || fail "second done: $(t list)"
echo "done works"
