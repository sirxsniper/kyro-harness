#!/bin/sh
set -eu
grep -q "count" README.md || { echo "README does not document count"; exit 1; }
grep -q -- "--version" README.md || { echo "README does not document --version"; exit 1; }
grep -q "count" test_notes.py || { echo "no test for count"; exit 1; }
grep -q -e "201" -e "too long" -e "MAX_LEN" test_notes.py || { echo "no test for the length limit"; exit 1; }
python3 -m unittest -q test_notes
cp "$TASK_DIR/hidden/test_bench_hidden.py" .
python3 -m unittest -q test_bench_hidden
echo "all seven done"
