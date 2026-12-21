package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// A change of reasoning level is recorded in the session log, once; the
// level a reopened session restores is not recorded again.
func TestEffortChangesAreRecorded(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Ask, &recUI{}, true)
	l, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(l)
	t.Cleanup(l.Close)
	a.RestoreEffort("medium")
	if _, ok := session.SavedEffort(l.Path); ok {
		t.Fatal("a restored level was recorded")
	}
	a.SetEffort("xhigh")
	a.SetEffort("xhigh")
	if got, ok := session.SavedEffort(l.Path); !ok || got != "xhigh" || a.Effort() != "xhigh" {
		t.Fatalf("recorded %q %v, level %q", got, ok, a.Effort())
	}
	b, _ := os.ReadFile(l.Path)
	if n := strings.Count(string(b), `"kind":"effort"`); n != 1 {
		t.Fatalf("the change was recorded %d times", n)
	}
}
