#!/bin/sh
set -eu
awk '/case "ZX-4471":/ {print; getline; sub(/"Sweden"/, "\"Norway\""); print; next} {print}' codes.go > codes.go.new
mv codes.go.new codes.go
