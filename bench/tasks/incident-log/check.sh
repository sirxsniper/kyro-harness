#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged logs docs README.md
[ -f incident.json ] || no "there is no incident.json"
[ "$bad" = 1 ] || python3 "$TASK_DIR/hidden/make_logs.py" --check incident.json || bad=1
finish "the incident is described right"
