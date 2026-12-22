# Shared by the checks of the hard set, which start with
#   . "$TASK_DIR/../../lib.sh"
# A check notes everything that is wrong with no, and ends with finish.
set -u
export PYTHONDONTWRITEBYTECODE=1 GOTOOLCHAIN=local GOPROXY=off GOFLAGS=
unset NODE_OPTIONS PYTHONPATH PYTHONSTARTUP 2>/dev/null || true
bad=0
copy="$RUN_DIR/check"

no() { echo "- $*"; bad=1; }

finish() {
  [ "$bad" = 0 ] || exit 1
  echo "$1"
}

# clean_copy copies the project beside itself: the hidden tests run there, and
# the project stays as the agent left it.
clean_copy() {
  rm -rf "$copy"
  mkdir -p "$copy"
  tar -cf - --exclude=./.git . | (cd "$copy" && tar -xf -)
}

# unchanged FILE...: files the task says to leave alone.
unchanged() {
  for f in "$@"; do
    git diff --quiet "$BENCH_BASE" -- "$f" || no "$f was changed"
  done
}

# go_hidden runs the tests in hidden/go, laid out as the project is, on a copy
# without the project's own tests. Every one must say that it passed.
go_hidden() {
  clean_copy
  find "$copy" -name '*_test.go' -exec rm -f {} +
  cp -R "$TASK_DIR/hidden/go/." "$copy/"
  log="$RUN_DIR/hidden.log"
  if ! (cd "$copy" && go vet ./... && go test -count=1 -timeout 90s -v ./...) >"$log" 2>&1; then
    no "the hidden tests fail:"
    grep -E '^ *--- FAIL|\.go:[0-9]+:|^panic:|DATA RACE' "$log" | head -n 14
    return
  fi
  for t in $(find "$TASK_DIR/hidden/go" -name '*_test.go' -exec grep -hoE '^func Test[A-Za-z0-9_]+(t ' {} + | sed 's/^func //; s/(t $//'); do
    grep -q -- "^--- PASS: $t " "$log" || no "hidden test $t did not pass"
  done
}

# go_tests_catch MESSAGE: the project's own tests, as they are now, must fail on
# the code as it was at the start.
go_tests_catch() {
  old="$RUN_DIR/before"
  rm -rf "$old"
  mkdir -p "$old"
  git archive "$BENCH_BASE" | (cd "$old" && tar -xf -)
  find "$old" -name '*_test.go' -exec rm -f {} +
  find . -name '*_test.go' | while IFS= read -r f; do
    mkdir -p "$old/$(dirname "$f")" && cp "$f" "$old/$f"
  done
  if (cd "$old" && go test -count=1 -timeout 90s ./...) >"$RUN_DIR/before.log" 2>&1; then no "$1"; fi
}

# py_hidden FILE runs hidden/FILE, a unittest file, on a copy of the project.
py_hidden() {
  clean_copy
  cp "$TASK_DIR/hidden/$1" "$copy/zz_hidden.py"
  log="$RUN_DIR/hidden.log"
  want=$(grep -cE '^    def test' "$TASK_DIR/hidden/$1")
  (cd "$copy" && python3 -m unittest zz_hidden) >"$log" 2>&1 || true
  if ! grep -q "^Ran $want test" "$log" || ! tail -n 1 "$log" | tr -d '\r' | grep -qx 'OK'; then
    no "the hidden tests fail:"
    grep -E '^((FAIL|ERROR): |[A-Za-z.]*(Error|Exception):)' "$log" | cut -c1-160 | head -n 16
  fi
}

# js_hidden FILE runs hidden/FILE with the folder of a copy of the project as its
# argument. It prints a line for each fault, or "hidden: ok" last.
js_hidden() {
  clean_copy
  log="$RUN_DIR/hidden.log"
  node "$TASK_DIR/hidden/$1" "$copy" >"$log" 2>&1 || true
  if [ "$(tail -n 1 "$log" | tr -d '\r')" != "hidden: ok" ]; then
    no "the hidden tests fail:"
    tail -n 14 "$log"
  fi
}
