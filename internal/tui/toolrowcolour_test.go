package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// The details after a shell call's exit code keep the row's colour: red on
// a failed call, dim on one that worked, as on every other row.
func TestShellRowKeepsItsColourAfterTheExitCode(t *testing.T) {
	inColour(t)
	for _, c := range []struct {
		display string
		isErr   bool
		code    string
		after   string
	}{
		{"exit 1 · 0.4s", true, sgrOf(sBad) + "exit 1", sgrOf(sBad) + " · 0.4s"},
		{"exit 0 · 0.0s", false, sgrOf(sOK) + "exit 0", sgrOf(sDim) + " · 0.0s"},
		{"notes/cli.py · +58 -3 · saved", false, sgrOf(sOK) + "+58", sgrOf(sDim) + " · saved"},
	} {
		e := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "python3 -m unittest -q", Display: c.display, IsError: c.isErr}
		row := renderToolEnd(e, 120, false)
		if !strings.Contains(row, c.code) {
			t.Fatalf("%q: the code's colour: %q", c.display, row)
		}
		i := strings.Index(row, c.code)
		rest := row[i+len(c.code):]
		if !strings.Contains(rest, c.after) {
			t.Fatalf("%q: after the code: %q", c.display, rest)
		}
		if got := ansi.Strip(row); !strings.HasSuffix(strings.Split(got, "\n")[0], strings.ReplaceAll(c.display, " -3", " −3")) {
			t.Fatalf("%q: text %q", c.display, got)
		}
	}
}
