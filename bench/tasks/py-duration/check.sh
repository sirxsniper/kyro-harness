#!/bin/sh
set -eu
cp "$TASK_DIR/hidden/test_bench_hidden.py" .
python3 -m unittest -q test_bench_hidden test_duration
echo "all tests pass"
