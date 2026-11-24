#!/bin/sh
set -eu
git show "$BENCH_BASE:inventory.py" > "$RUN_DIR/inventory.before.py"
python3 "$TASK_DIR/hidden/same.py" "$RUN_DIR/inventory.before.py" inventory.py
cp "$TASK_DIR/hidden/test_bench_hidden.py" .
python3 -m unittest -q test_inventory test_bench_hidden
echo "capped, nothing else changed"
