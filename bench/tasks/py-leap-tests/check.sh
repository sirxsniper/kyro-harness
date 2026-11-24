#!/bin/sh
set -eu
git diff --quiet "$BENCH_BASE" -- leap.py || { echo "leap.py was changed"; exit 1; }
[ -f test_leap.py ] || { echo "no test_leap.py"; exit 1; }
python3 -m unittest -q test_leap || { echo "the tests fail on the correct code"; exit 1; }
cp leap.py "$RUN_DIR/leap.py.orig"
for bug in "$TASK_DIR"/hidden/bug*.py; do
  cp "$bug" leap.py
  rm -rf __pycache__
  if python3 -m unittest -q test_leap >/dev/null 2>&1; then
    cp "$RUN_DIR/leap.py.orig" leap.py
    echo "the tests did not catch $(basename "$bug")"
    exit 1
  fi
done
cp "$RUN_DIR/leap.py.orig" leap.py
echo "every planted bug was caught"
