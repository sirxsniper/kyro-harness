package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// askedIn reports whether a request after the first from was sent with a
// note that holds want as its last message.
func askedIn(seen [][]provider.Message, from int, want string) bool {
	for i := from; i < len(seen); i++ {
		if req := seen[i]; len(req) > 0 && strings.Contains(fmt.Sprint(req[len(req)-1].Content), want) {
			return true
		}
	}
	return false
}

// The work of a builder in the background is checked at the end of the
// turn its report wakes: a page it made needs its pictures, though that
// turn changed nothing itself.
func TestBuilderPageIsPicturedInTheWakeTurn(t *testing.T) {
	withScreens(t)
	f := &twoFaced{
		main: []string{
			call("agent", map[string]string{"role": "builder", "task": "build the page", "background": "true"}),
			"The builder is on it.",
		},
		sub: []string{
			call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
			"Built index.html.",
			"Not verified: the page was not pictured.",
		},
		subGate: make(chan struct{}),
	}
	a, _ := newTestAgent(t, f.serve(t).URL, permission.Full, &recUI{}, false)
	a.SetSubagents(1)
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: now, Results: map[string]string{}, PhaseStart: map[string]time.Time{"build": now}, PhaseEnd: map[string]time.Time{}}
	if err := a.Run(context.Background(), "build the shop page"); err != nil {
		t.Fatal(err)
	}
	if askedIn(f.mainSeen, 1, "draws a screen") {
		t.Fatal("nothing is checked while the builder works")
	}
	close(f.subGate)
	waitEnded(t, a, 1)
	before := len(f.mainSeen)
	if err := a.Continue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !askedIn(f.mainSeen, before+1, "draws a screen (index.html)") {
		for _, r := range f.mainSeen[before:] {
			t.Logf("%.300s", lastText(r))
		}
		t.Fatal("the builder's page is asked for its pictures in the turn its report woke")
	}
}

// A turn that changed a file and ended while a reviewer worked was checked
// by no one: the turn the reviewer's report wakes asks for its proof. A
// turn that only started an agent leaves nothing to ask about, whatever
// an earlier turn left unproven.
func TestTurnLeftToAnAgentIsProvenAfterIt(t *testing.T) {
	f := &twoFaced{
		main: []string{
			call("write_file", map[string]string{"file_path": "add.py", "content": "import sys\nprint(int(sys.argv[1]) + int(sys.argv[2]))\n"}) + "\n" +
				call("agent", map[string]string{"role": "reviewer", "task": "review add.py", "background": "true"}),
			"The reviewer is on it.",
			"I will carry on when it reports.",
		},
		sub:     []string{"No findings."},
		subGate: make(chan struct{}),
	}
	a, _ := newTestAgent(t, f.serve(t).URL, permission.Full, &recUI{}, false)
	a.cfg.Checks, a.env.Checks = nil, nil
	a.SetSubagents(1)
	if err := a.Run(context.Background(), "write add.py and have it reviewed"); err != nil {
		t.Fatal(err)
	}
	if askedIn(f.mainSeen, 1, "This project has no checks Kyro can run") {
		t.Fatal("nothing is checked while the reviewer works")
	}
	close(f.subGate)
	waitEnded(t, a, 1)
	before := len(f.mainSeen)
	if err := a.Continue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !askedIn(f.mainSeen, before+1, "This project has no checks Kyro can run, so nothing has proved your change yet (add.py)") {
		t.Fatal("the change of the turn that started the reviewer is asked for its proof")
	}

	// add.py is still unproven; a turn that changes nothing and only starts
	// a reviewer owes nothing more.
	g := &twoFaced{
		main: []string{
			call("agent", map[string]string{"role": "reviewer", "task": "review it again", "background": "true"}),
			"The reviewer is on it.",
			"I will carry on when it reports.",
		},
		sub:     []string{"No findings."},
		subGate: make(chan struct{}),
	}
	b, _ := newTestAgent(t, g.serve(t).URL, permission.Full, &recUI{}, false)
	b.cfg.Checks, b.env.Checks = nil, nil
	b.SetSubagents(1)
	b.State().MarkChange(filepath.Join(b.cfg.Root, "add.py"), tools.Delta{Added: 9, Made: true, Sized: true})
	if err := b.Run(context.Background(), "review it again"); err != nil {
		t.Fatal(err)
	}
	close(g.subGate)
	waitEnded(t, b, 1)
	before = len(g.mainSeen)
	if err := b.Continue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if askedIn(g.mainSeen, before+1, "This project has no checks Kyro can run") || !b.State().Unverified() {
		t.Fatal("an earlier turn's change is not asked about in a turn that changed nothing")
	}
}
