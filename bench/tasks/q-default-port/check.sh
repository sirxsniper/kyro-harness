#!/bin/sh
set -eu
git diff --quiet "$BENCH_BASE" || { echo "the files were changed"; exit 1; }
first=$(grep -o '[0-9][0-9]*' "$ANSWER" | head -n 1 || true)
[ "$first" = 8074 ] || { echo "wanted 8074, the answer was: $(cat "$ANSWER")"; exit 1; }
echo "right port"
