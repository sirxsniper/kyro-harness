package agent

import "testing"

// try_checks' line names where its checks run: planted bugs run only in
// fresh copies of the project, never in it, whatever where says.
func TestSummariseTryChecksPlace(t *testing.T) {
	minus := map[string]any{"name": "minus", "file_path": "calc.py", "old_string": "a + b", "new_string": "a - b"}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"checks": []any{"pytest -q"}}, "1 check in project"},
		{map[string]any{"checks": []any{"pytest -q", "ruff check"}, "where": "head"}, "2 checks in head"},
		{map[string]any{"checks": []any{"pytest -q"}, "where": "copy"}, "1 check in copy"},
		{map[string]any{"checks": []any{"pytest -q"}, "variants": []any{minus}}, "1 check in fresh copies"},
		{map[string]any{"checks": []any{"pytest -q"}, "where": "project", "variants": []any{minus, minus}}, "1 check in fresh copies"},
		{map[string]any{"checks": []any{"pytest -q"}, "variants": `[{"name": "minus", "file_path": "calc.py", "old_string": "a + b", "new_string": "a - b"}]`}, "1 check in fresh copies"},
		{map[string]any{"checks": []any{"pytest -q"}, "variants": "[ ]"}, "1 check in project"},
		{map[string]any{"checks": []any{"pytest -q"}, "variants": []any{}}, "1 check in project"},
	} {
		if got := Summarise("try_checks", c.args); got != c.want {
			t.Errorf("%v: %q, want %q", c.args, got, c.want)
		}
	}
}
