package agent

import "testing"

// A display read after its summary gives only what it adds: the summary
// it repeats, or the path the summary names already, is left out.
func TestAfterPathDropsWhatTheSummarySays(t *testing.T) {
	cases := []struct{ tool, summary, display, want string }{
		{"read_file", "calc.go", "calc.go · 16 lines", "16 lines"},
		{"run_shell_command", "go test ./...", "exit 0 · 200ms", "exit 0 · 200ms"},
		{"read_file", "calc.go", "calc.go", ""},
		{"read_file", "calc.go", "", ""},
		{"read_file", "calc.go", "calc.go: the content holds markers", "the content holds markers"},
		{"write_file", "~/.kyro/tmp/scratch/probe-sim.js", "~/.kyro/tmp/scratch/probe-sim.js · new, +2 lines", "new, +2 lines"},
		{"write_file", "~/my notes/a b.js", "~/my notes/a b.js · new, +2 lines", "new, +2 lines"},
		{"grep_search", "“tick” in src", "src does not exist; leave path out", "does not exist; leave path out"},
		{"lsp", "hover src/calc.go:3", "src/calc.go cannot be read: permission denied", "cannot be read: permission denied"},
		{"read_file", "src/calc.go", "src/calc…", ""},
		{"run_shell_command", "cat calc.go", "calc.go: no such file", "calc.go: no such file"},
		{"", "", "arguments were not valid JSON", "arguments were not valid JSON"},
	}
	for _, c := range cases {
		if got := AfterPath(c.tool, c.summary, c.display); got != c.want {
			t.Errorf("AfterPath(%q, %q, %q) = %q, want %q", c.tool, c.summary, c.display, got, c.want)
		}
	}
}

// LeadPath gives the path it split off, so a line that names it already
// can go on from it, and leaves a text that starts with another path.
func TestLeadPathSplitsOnlyThePathTheSummaryNames(t *testing.T) {
	p, rest, ok := LeadPath("write_file", "src/sim.js", "src/sim.js cannot be written: disk full")
	if !ok || p != "src/sim.js" || rest != "cannot be written: disk full" {
		t.Errorf("got %q, %q, %v", p, rest, ok)
	}
	if _, rest, ok := LeadPath("write_file", "src/sim.js", "src/sim.json is a folder"); ok || rest != "src/sim.json is a folder" {
		t.Errorf("another path is left as it is: %q, %v", rest, ok)
	}
	if _, _, ok := LeadPath("run_shell_command", "cat src/sim.js", "src/sim.js: no such file"); ok {
		t.Error("a command names no path of its own")
	}
}
