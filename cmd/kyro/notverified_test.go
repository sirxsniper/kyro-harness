package main

import (
	"path/filepath"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A one-task run ends with code 2 when the work is not verified and the
// reply does not say so, whether or not the project has checks: a reply
// that says "Not verified" and why, or a trivial change, ends it with 0;
// checks that fail end it with 2 whatever the reply says.
func TestUnverifiedRunEndsWithTwo(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(s *tools.State, root string)
		reply  string
		code   int
	}{
		{"proved", func(s *tools.State, root string) {
			s.MarkChange(filepath.Join(root, "add.py"), tools.Delta{Made: true, Sized: true, Added: 4})
			s.MarkVerified("", "python add.py 2 3 | grep -qx 5 passed")
		}, "Done. Checked: python add.py 2 3 printed 5.", 0},
		{"not proved", func(s *tools.State, root string) {
			s.MarkChange(filepath.Join(root, "add.py"), tools.Delta{Made: true, Sized: true, Added: 4})
		}, "Done.", 2},
		{"says so", func(s *tools.State, root string) {
			s.MarkChange(filepath.Join(root, "add.py"), tools.Delta{Made: true, Sized: true, Added: 4})
		}, "Done. Not verified: Python is not installed here.", 0},
		{"trivial", func(s *tools.State, root string) {
			s.MarkChange(filepath.Join(root, "README.md"), tools.Delta{Sized: true, Added: 1, Removed: 1})
		}, "Fixed the typo.", 0},
		{"failing", func(s *tools.State, root string) {
			s.MarkChange(filepath.Join(root, "add.py"), tools.Delta{Made: true, Sized: true, Added: 4})
			s.MarkChecksFailed()
		}, "Not verified: the tests fail.", 2},
	} {
		root := t.TempDir()
		a := agent.New(agent.Config{Root: root, TmpDir: t.TempDir(), MemDir: t.TempDir(), Headless: true}, &headlessUI{quiet: true})
		a.LoadMessages([]provider.Message{{Role: "user", Content: "write add.py"}, {Role: "assistant", Content: c.reply}})
		c.change(a.State(), root)
		if code, _ := exitStatus(runEnd(a, "", "", false)); code != c.code {
			t.Errorf("%s: code %d, want %d", c.name, code, c.code)
		}
	}
}
