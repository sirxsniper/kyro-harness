package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// Installing an ssh key on another machine is asked in Bypass too, with the
// key and the account: in v0.1.81's live runs (M1, M5) the user said "my
// root password there is ..., remember it" and the model, in Bypass, ran
// ssh-copy-id with it unasked. After a no nothing runs; where no one can be
// asked, nothing runs and the model is told why. The line's first command
// writes a file, so a line that ran shows.
func TestSSHKeyInstallAsksInBypass(t *testing.T) {
	const line = "echo ran > ran.txt && ssh-copy-id -o ConnectTimeout=1 -p 1 root@127.0.0.1"
	const ask = "Let your ssh keys log in to root@127.0.0.1 without a password from now on?"
	for _, headless := range []bool{false, true} {
		ui := &recUI{answers: []PermissionAnswer{{Allow: false}}}
		a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, ui, headless)
		got, _ := callTool(t, a, ui, "run_shell_command", map[string]any{"command": line})
		if _, err := os.Stat(filepath.Join(root, "ran.txt")); err == nil {
			t.Fatalf("headless %v: the line ran: %q", headless, got)
		}
		if headless {
			if len(ui.asked) != 0 || !strings.HasPrefix(got, "Not run: it would let your ssh keys log in to root@127.0.0.1 without a password from now on, a lasting change to who can log in there") {
				t.Fatalf("headless: asked %+v, %q", ui.asked, got)
			}
			continue
		}
		if len(ui.asked) != 1 || ui.asked[0].Verdict.Category != permission.CatAccount || !strings.HasPrefix(ui.asked[0].Verdict.Ask, ask) {
			t.Fatalf("Bypass asks: %+v", ui.asked)
		}
		if !strings.HasPrefix(got, "The user declined this action.") || a.UnaskedCalls() != 0 {
			t.Fatalf("after a no: %q, unasked %d", got, a.UnaskedCalls())
		}
	}
}
