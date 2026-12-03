package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// outsideCall is text a model can write into a call's arguments that moves
// the cursor, erases what a row drew or ends a line: a move to the first
// column, an erase of the whole row and of its start, a tab, a carriage
// return and a C1 next line.
const outsideCall = "x\x1b[1Gover\tz\x1b[2K\x1b[1Kgone\rcr\u0085nl"

// permRequests are permission requests whose shown parts each hold text:
// the folder a command runs in, the file an edit changes, where checks
// run, the agent asking, and why it asks with the part that makes it ask.
func permRequests(text string) []agent.PermissionRequest {
	return []agent.PermissionRequest{
		{Tool: "run_shell_command", Summary: "ls", Args: map[string]any{"command": "ls", "directory": "build/" + text}},
		{Tool: "edit", Summary: "f", Args: map[string]any{"file_path": "/tmp/a" + text + ".go", "old_string": "a", "new_string": "b"}},
		{Tool: "write_file", Summary: "f", Args: map[string]any{"file_path": "game/" + text + ".json", "content": "{}"}},
		{Tool: "try_checks", Summary: "checks", Args: map[string]any{"where": "sub" + text, "checks": []any{"go test ./..."}}},
		{Tool: "run_shell_command", Summary: "ls", Sub: "builder" + text, Args: map[string]any{"command": "ls"}},
		{Tool: "run_shell_command", Summary: "ls", Args: map[string]any{"command": "ls"}, Verdict: permission.Verdict{Reason: "it runs " + text, Detail: "detail " + text}},
		{Tool: "glob", Summary: "*.go", Args: map[string]any{"pattern": "*.go", "path": "/etc/" + text}, Verdict: permission.Verdict{Reason: "outside the project", Detail: "/etc/" + text}},
	}
}

// A permission box draws what the model wrote into the call made safe to
// draw: the folder, the file, where checks run, the agent's name and why
// it asks. A move to the first column or an erase in them leaves the box
// whole, its left side and its right side on every row, and nothing of
// them reaches the terminal.
func TestPermissionBoxDrawsTheCallSafely(t *testing.T) {
	for _, sz := range [][2]int{{203, 52}, {120, 40}, {80, 24}} {
		for i, r := range permRequests(outsideCall) {
			d := newDriftRun(t, sz[0], sz[1], false, false)
			d.m.running, d.m.started = true, time.Now()
			d.frame()
			d.step = fmt.Sprintf("request %d (%s)", i, r.Tool)
			d.m.Update(permMsg{req: r, reply: make(chan agent.PermissionAnswer, 1)})
			d.frame()
			d.frame()
			if len(d.found) > 0 {
				t.Errorf("%dx%d %s:%s", sz[0], sz[1], d.step, d.report())
			}
		}
	}
}

// The renderer keeps neither a move back over what a row holds nor an
// erase of the row's start or of the whole row, whatever reaches it: the
// box's left side stays in column 1 on every row.
func TestPermissionBoxKeepsItsLeftSide(t *testing.T) {
	for _, dir := range []string{"build/\x1b[1GXXXX", "build/out\x1b[2K", "build/out\x1b[1K"} {
		d := newDriftRun(t, 120, 40, false, false)
		d.m.running, d.m.started = true, time.Now()
		d.frame()
		r := agent.PermissionRequest{Tool: "run_shell_command", Summary: "make", Args: map[string]any{"command": "make", "directory": dir}}
		d.m.Update(permMsg{req: r, reply: make(chan agent.PermissionAnswer, 1)})
		d.frame()
		if row, what := d.vt.boxEdgesOff(d.h-d.m.fv.footRows, d.h); what != "" {
			t.Errorf("%q: row %d: %s: %q", dir, row, what, strings.TrimRight(d.vt.screen()[row], " "))
		}
		// The same row, reaching the renderer as it came.
		raw := "│ in " + dir + ": │"
		d.f.Draw(strings.Repeat("\n", d.h-1) + raw)
		if got := d.vt.grid[d.h-1][0].s; got != "│" {
			t.Errorf("%q drawn raw: column 0 holds %q, not the box's side: %q", dir, got, strings.TrimRight(d.vt.screen()[d.h-1], " "))
		}
	}
}
