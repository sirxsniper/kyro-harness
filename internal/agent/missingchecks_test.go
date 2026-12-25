package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Checks that could not run here (their command is not installed) are no
// failure of the work: a change of code is asked for its proof as in a
// folder with no checks, twice, and then for a reply that says it is not
// verified.
func TestChecksThatCannotRunLeaveTheProofAsks(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "add.py", "content": "import sys\nprint(int(sys.argv[1]) + int(sys.argv[2]))\n"}),
		"Done.", "Done, it works.", "It is done.", "Not verified: Python is not installed here.", "Never sent.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	check := "kyro-no-such-tool --check ."
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	a.Run(context.Background(), "write add.py")
	if n := len(proofNotes(seen)); n != 2 || len(seen) != 5 {
		t.Fatalf("asked for proof twice, then the note, then the reply that says so: %d asks, %d calls", n, len(seen))
	}
	if !strings.Contains(lastText(seen[4]), "Your reply ends the turn, but the work is not proven") {
		t.Fatalf("the last note: %s", lastText(seen[4]))
	}
}
