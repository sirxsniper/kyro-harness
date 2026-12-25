package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// fileChecksRun runs a turn that writes path with content, in a project
// whose own checks are own, with a plan built now whose one check only
// looks at the file; replies follow the write.
func fileChecksRun(t *testing.T, own []string, path, content string, replies ...string) (*Agent, [][]provider.Message) {
	t.Helper()
	var seen [][]provider.Message
	srv := fakeQwen(t, append([]string{call("write_file", map[string]string{"file_path": path, "content": content})}, replies...), &seen)
	t.Cleanup(srv.Close)
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.cfg.Checks, a.env.Checks = own, own
	a.State().SetNowChecks([]string{"test -f " + path})
	a.Run(context.Background(), "write "+path)
	return a, seen
}

// A plan's checks that only look at files prove no change of code when
// Kyro runs them at the end of a turn either, as when the model gives them
// to verify: they passed, so nothing failed and nothing is to fix, and the
// model is asked to prove the change itself, as in a folder with no
// checks. So too when the project's own check cannot run here (its command
// is not installed) and the plan's file checks are all that ran.
func TestPlanFileChecksProveNoCodeAtTheEnd(t *testing.T) {
	for _, own := range [][]string{nil, {"kyro-no-such-tool --check ."}} {
		a, seen := fileChecksRun(t, own, "add.py", "import sys\nprint(int(sys.argv[1]) + int(sys.argv[2]))\n",
			"Done.", "Done, it works.", "It is done.", "Not verified: Python is not installed here.", "Never sent.")
		if broken := a.State().ChecksFailed() && !a.State().FailingMissing(); !a.State().Unverified() || broken {
			t.Fatalf("own %v: the file check passed and proved nothing: unverified %v, failing %v", own, a.State().Unverified(), broken)
		}
		for i, req := range seen {
			if i > 0 && strings.Contains(lastText(req), "they failed") {
				t.Fatalf("own %v: no check failed: %s", own, lastText(req))
			}
		}
		if n := len(proofNotes(seen)); n != 2 || len(seen) != 5 {
			t.Fatalf("own %v: asked for proof twice, then the note, then the reply that says so: %d asks, %d calls", own, n, len(seen))
		}
	}
	// A change of the docs is all such a check can prove, and it proves it.
	a, seen := fileChecksRun(t, nil, "README.md", "# Add\n\nAdds two numbers.\n\nRun it with two numbers.\n", "Done.", "Never sent.")
	if a.State().Unverified() || len(seen) != 2 {
		t.Fatalf("a plan's file check proves a change of the docs: unverified %v, %d calls", a.State().Unverified(), len(seen))
	}
}
