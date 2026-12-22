#!/bin/sh
set -eu
mkdir -p data
node "$TASK_DIR/hidden/products.js" >data/products.json
