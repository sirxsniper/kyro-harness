package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The note on a corrected check comes before what Kyro knows of the
// builder's verify, whatever that is: switching to the new check comes
// first, and the verdict after it is what to do when the reason does not
// hold.
func TestCorrectedCheckNoteComesBeforeTheVerdict(t *testing.T) {
	a, root := snapAgent(t, "build")
	dir := filepath.Join(root, ".kyro", "checks")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "greeting.sh"), []byte("true\n"), 0o644)
	a.State().Workflow.Checks = []string{"sh .kyro/checks/greeting.sh"}
	start := time.Now()
	b := a.child("builder", &recUI{})
	os.WriteFile(filepath.Join(dir, "greeting-2.sh"), []byte("true\n"), 0o644)
	if r := (tools.Verify{}).Run(context.Background(), b.env, nil); r.IsError {
		t.Fatalf("verify: %s", r.Content)
	}
	const note = "The builder wrote a corrected check (.kyro/checks/greeting-2.sh). First read its reason in the report."
	for _, c := range []struct {
		name, verdict string
		change        func()
	}{
		{"verified", "the step is verified, so advance without running verify again", func() {}},
		{"changed since", "It changed files after its last passing verify", func() { shellIn(t, b.env, "echo two >> a.txt") }},
	} {
		c.change()
		got := a.wakePrompt(builderItem(start))
		n, v := strings.Index(got, note), strings.Index(got, c.verdict)
		if n < 0 || v < 0 || n > v {
			t.Fatalf("%s: the note comes before the verdict: %q", c.name, got)
		}
		if !strings.Contains(got[n:v], "If it does not hold, go on as follows.") {
			t.Fatalf("%s: the note says the verdict is for a reason that does not hold: %q", c.name, got)
		}
	}
}
