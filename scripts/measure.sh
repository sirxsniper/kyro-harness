#!/bin/sh
# Measure Kyro's speed and footprint against its targets: start-up under
# 50 ms, idle memory under 40 MB, tool definitions under 2,000 tokens.
#   scripts/measure.sh              build, measure and print a table
#   scripts/measure.sh --json       the same as JSON
#   scripts/measure.sh --runs 40    more start-up runs
# The prompt size is counted by the model set up in Kyro's settings
# ($KYRO_HOME or ~/.kyro); with no model it is estimated.
# The start screen runs in a pseudo-terminal made by the script command, or
# in a pseudo console (ConPTY) on Windows.
set -eu
cd "$(dirname "$0")/.."
out=dist/measure
mkdir -p "$out"

echo "Building…" >&2
go build -o "$out/kyro-dev" ./cmd/kyro
go build -trimpath -ldflags "-s -w" -o "$out/kyro" ./cmd/kyro

bytes() { wc -c < "$1" | tr -d ' '; }
mb() { awk -v b="$1" 'BEGIN { printf "%.1f MB", b / 1048576 }'; }
rel=$(bytes "$out/kyro")
dev=$(bytes "$out/kyro-dev")
gz=$(gzip -9 -c "$out/kyro" | wc -c | tr -d ' ')
echo "Binary size: release build $(mb "$rel") ($(mb "$gz") compressed), development build $(mb "$dev")" >&2
echo >&2

"$out/kyro" bench speed "$@"
