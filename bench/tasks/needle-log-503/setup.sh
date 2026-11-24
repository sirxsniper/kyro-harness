#!/bin/sh
set -eu
mkdir -p logs
awk 'BEGIN {
  split("/api/items /api/orders /api/users /api/503-report /health /api/cart", p, " ")
  split("200 200 200 201 204 304 404 500 200 302", s, " ")
  for (i = 1; i <= 6000; i++) {
    st = s[(i * 7) % 10 + 1]
    if (i == 4217) st = 503
    ms = (i * 37) % 900 + 3
    if (i % 250 == 0) ms = 503
    printf "2026-11-20T%02d:%02d:%02dZ req=r%06d status=%d path=%s ms=%d\n", int(i / 3600) % 24, int(i / 60) % 60, i % 60, i, st, p[(i * 3) % 6 + 1], ms
  }
}' > logs/server.log
