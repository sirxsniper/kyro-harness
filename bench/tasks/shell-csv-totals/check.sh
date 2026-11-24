#!/bin/sh
set -eu
git diff --quiet "$BENCH_BASE" -- sales.csv || { echo "sales.csv was changed"; exit 1; }
[ -f totals.csv ] || { echo "no totals.csv"; exit 1; }
got=$(tr -d '\r' < totals.csv | sed -e '/^$/d')
want="region,total
Central,1000.00
East,250.00
North,140.00
South,100.10
West,0.99"
[ "$got" = "$want" ] || { echo "totals.csv is:"; echo "$got"; exit 1; }
echo "totals right"
