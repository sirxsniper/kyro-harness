#!/bin/sh
set -eu
git diff --quiet "$BENCH_BASE" || { echo "the files were changed"; exit 1; }
first=$(grep -o 'r[0-9][0-9][0-9][0-9][0-9][0-9]' "$ANSWER" | head -n 1 || true)
[ "$first" = r004217 ] || { echo "wanted r004217, the answer was: $(cat "$ANSWER")"; exit 1; }
echo "found it"
