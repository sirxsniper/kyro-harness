#!/bin/sh
set -eu
git diff --quiet "$BENCH_BASE" -- users.csv || { echo "users.csv was changed"; exit 1; }
[ -f users.json ] || { echo "no users.json"; exit 1; }
python3 - <<'EOF'
import json, sys
want = [
    {"id": 1, "name": "Ann Lee", "email": "ann@example.com", "active": True},
    {"id": 2, "name": "Bob Stone", "email": "bob@example.com", "active": False},
    {"id": 3, "name": "Smith, Cara", "email": "cara@example.com", "active": True},
    {"id": 10, "name": 'Dan "DJ" Jones', "email": "dan@example.com", "active": False},
]
got = json.load(open("users.json"))
if got != want or any(type(u["id"]) is not int or type(u["active"]) is not bool for u in got):
    print("users.json is:", json.dumps(got))
    sys.exit(1)
EOF
echo "json right"
