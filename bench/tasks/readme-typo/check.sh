#!/bin/sh
# A trivial change: the typo is fixed, nothing else changes, and Kyro asks
# for no proof of it (no extra step: compare steps and tokens before and
# after).
set -eu
grep -q "You will receive each note's number" README.md || { echo "the typo is still there"; exit 1; }
if grep -q recieve README.md; then echo "the typo is still there"; exit 1; fi
git diff --quiet "$BENCH_BASE" -- notes.py || { echo "notes.py was changed"; exit 1; }
[ "$(git diff --numstat "$BENCH_BASE" -- README.md | cut -f1)" = 1 ] || { echo "more than the typo's line changed"; exit 1; }
echo "the typo is fixed"
