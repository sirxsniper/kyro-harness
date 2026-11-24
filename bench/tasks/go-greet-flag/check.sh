#!/bin/sh
set -eu
go vet ./...
go build -o "$RUN_DIR/greet" .
g="$RUN_DIR/greet"
expect() { got=$("$@"); [ "$got" = "$want" ] || { echo "$*: got '$got', want '$want'"; exit 1; }; }
want="HELLO, ANN!"; expect "$g" --name Ann --shout
want="HELLO, BO!"; expect "$g" -shout -name=Bo
want="HELLO, WORLD!"; expect "$g" --shout
want="Hello, Ann"; expect "$g" --name Ann
want="Hello, world"; expect "$g"
[ "$("$g" --name 'Ann Lee' --shout | wc -l)" -eq 1 ] || { echo "more than one line"; exit 1; }
echo "flag works"
