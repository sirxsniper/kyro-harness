package agent

import (
	"strings"
	"testing"
)

func TestSummaryLines(t *testing.T) {
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"workflow", map[string]any{"action": "checks"}, "checks"},
		{"workflow", map[string]any{"action": "start", "goal": "Add tags"}, "start Add tags"},
		{"verify", nil, "the project's checks"},
		{"verify", map[string]any{"checks": []any{"go vet ./..."}}, "the project's checks + go vet ./..."},
		{"verify", map[string]any{"checks": []any{"test \"$(x)\" = y"}}, "the project's checks + 1 given"},
		{"verify", map[string]any{"checks": []any{"a", "b"}}, "the project's checks + 2 given"},
		{"grep_search", map[string]any{"pattern": `def test_|class \w+Test`, "path": "test_notes.py"}, `“def test_|class \w+Test” in test_notes.py`},
		{"grep_search", map[string]any{"pattern": `"quoted"`}, `“"quoted"”`},
		{"web_search", map[string]any{"query": "go 1.24 release"}, "search “go 1.24 release”"},
		{"agent", map[string]any{"role": "reviewer", "task": "Review the change.", "background": "true"}, "reviewer · Review the change"},
	}
	for _, c := range cases {
		got := Summarise(c.tool, c.args)
		if got != c.want {
			t.Errorf("%s %v: got %q, want %q", c.tool, c.args, got, c.want)
		}
		if strings.Contains(got, "  ") {
			t.Errorf("%s: a double space in %q", c.tool, got)
		}
	}
}
