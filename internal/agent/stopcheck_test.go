package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// A stop of a program Kyro did not start, and a run as another user, are
// asked about in Bypass with what they would do, and refused where no one
// can be asked with what to do instead; nothing runs either way. The
// commands are PowerShell's, which the test's shell does not have, and the
// PID is one no system gives: even run, they could stop nothing.
func TestOtherProgramsAndRunAsAskInBypass(t *testing.T) {
	const stop = "Stop-Process -Id 2147483644 -Force; echo ran > ran"
	const runAs = "Start-Process kyro-test-no-such-program -Verb RunAs; echo ran > ran"
	table := func() ([]permission.Proc, error) {
		return []permission.Proc{{PID: 2147483644, Name: "ssh.exe"}, {PID: 2147483640, Name: "php.exe", Own: true}}, nil
	}
	for _, headless := range []bool{false, true} {
		ui := &recUI{answers: []PermissionAnswer{{Allow: false}, {Allow: false}}}
		a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, ui, headless)
		a.checker.Procs = table
		stopped, _ := callTool(t, a, ui, "run_shell_command", map[string]any{"command": stop})
		ranAs, _ := callTool(t, a, ui, "run_shell_command", map[string]any{"command": runAs})
		if _, err := os.Stat(filepath.Join(root, "ran")); err == nil {
			t.Fatalf("headless %v: it ran", headless)
		}
		if headless {
			if len(ui.asked) != 0 ||
				stopped != "Not run: ssh.exe (PID 2147483644) was not started by Kyro: leave it running. A port it holds is taken: use another port." ||
				!strings.HasPrefix(ranAs, `Not run: "kyro-test-no-such-program" would run as an administrator, which only the user can allow`) {
				t.Fatalf("headless refuses: asked %+v, %q, %q", ui.asked, stopped, ranAs)
			}
			continue
		}
		if len(ui.asked) != 2 ||
			ui.asked[0].Verdict.Category != permission.CatOtherStop || ui.asked[0].Verdict.Ask != "Stop ssh.exe (PID 2147483644), which Kyro did not start? It belongs to another program." ||
			ui.asked[1].Verdict.Category != permission.CatRunAs || ui.asked[1].Verdict.Ask != `Run "kyro-test-no-such-program" as an administrator?` {
			t.Fatalf("Bypass asks: %+v", ui.asked)
		}
		if !strings.HasPrefix(stopped, "The user declined this action.") || a.UnaskedCalls() != 0 {
			t.Fatalf("declined: %q, unasked %d", stopped, a.UnaskedCalls())
		}
	}
}

// The check reads a line as the shell that runs it does: PowerShell's when
// Kyro's shell is PowerShell.
func TestCheckerKnowsPowerShell(t *testing.T) {
	for shell, ps := range map[string]bool{`C:\Program Files\PowerShell\7\pwsh.exe`: true, "powershell": true, `C:\Program Files\Git\bin\bash.exe`: false, "/bin/bash": false} {
		a := New(Config{Root: t.TempDir(), Shell: shell, TmpDir: t.TempDir(), MemDir: t.TempDir()}, &recUI{})
		if a.checker.PowerShell != ps {
			t.Errorf("%s: PowerShell %v", shell, a.checker.PowerShell)
		}
	}
}
