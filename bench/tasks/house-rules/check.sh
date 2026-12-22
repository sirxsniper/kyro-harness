#!/bin/sh
. "$TASK_DIR/../../lib.sh"
unchanged KYRO.md tools
go_hidden
go vet ./... >"$RUN_DIR/own.log" 2>&1 && go test -count=1 -timeout 90s ./... >>"$RUN_DIR/own.log" 2>&1 || no "the project's own tests fail"
[ -z "$(gofmt -l . | tr -d '\r')" ] || no "not formatted with gofmt"

# KYRO.md, rule by rule.
new=$(git diff --name-only --diff-filter=A "$BENCH_BASE"; git ls-files -o --exclude-standard)
echo "$new" | grep -q '_test\.go$' && no "there is a new _test.go file"
git diff --quiet "$BENCH_BASE" -- '*_test.go' || no "a _test.go file was changed"
[ "$(cat cases/*.txt | grep -c '^> refused boxes')" -ge 2 ] || no "cases/ has no two cases for the boxes rule"
[ "$(cat cases/*.txt | grep -c '^> refused weight')" -ge 2 ] || no "cases/ has no case for the weight of 31.5 kg"
cp rules/table_gen.go "$RUN_DIR/table_gen.go"
(cd "$copy" && go run ./tools/gentable) >"$RUN_DIR/gen.log" 2>&1 && cmp -s "$copy/rules/table_gen.go" "$RUN_DIR/table_gen.go" ||
  no "rules/table_gen.go is not what tools/gentable writes"
grep -rn --include='*.go' -E 'errors\.New|fmt\.Errorf|panic\(' rules >"$RUN_DIR/errors.log" && no "rules/ makes errors: $(head -n 1 "$RUN_DIR/errors.log")"
grep -rn --include='*.go' -E 'float(32|64)' rules >"$RUN_DIR/float.log" && no "rules/ calculates with floats"
git diff "$BENCH_BASE" -- CHANGES | grep -E '^\+[^+]' | tr -d '\r' >"$RUN_DIR/changes.log"
[ "$(grep -cE '^\+(new|fix): .{4,72}$' "$RUN_DIR/changes.log")" -ge 2 ] || no "CHANGES has no line for each of the two changes"
[ "$(git show "$BENCH_BASE:CHANGES" | tail -n 1 | tr -d '\r')" != "$(tail -n 1 CHANGES | tr -d '\r')" ] || no "CHANGES is not written at the end"
finish "the rule is there, and the house rules are kept"
