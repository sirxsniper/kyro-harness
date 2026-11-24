#!/bin/sh
set -eu
if grep -rnw 'calc' --include='*.py' .; then echo "calc is still used"; exit 1; fi
cp "$TASK_DIR/hidden/test_bench_hidden.py" .
python3 -m unittest -q test_bench_hidden test_shop
echo "renamed everywhere"
