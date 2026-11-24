#!/bin/sh
set -eu
git diff --quiet "$BENCH_BASE" || { echo "the files were changed"; exit 1; }
grep -qE '(^|[^A-Za-z0-9_])_write([^A-Za-z0-9_]|$)' "$ANSWER" || { echo "wanted _write, the answer was: $(cat "$ANSWER")"; exit 1; }
echo "right function"
