package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// failedAgainNotes counts the notes that tell the model the checks still
// fail.
func failedAgainNotes(seen [][]provider.Message) int {
	n := 0
	for i, req := range seen {
		if i > 0 && len(req) > 0 && strings.Contains(fmt.Sprint(req[len(req)-1].Content), "The checks still fail") {
			n++
		}
	}
	return n
}

// What a check wrote while verify proved the work (its output, a build) is
// the check's, not a change of the work: the work stays proven, and
// nothing more is asked.
func TestCheckOutputIsNoChange(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "calc.sh", "content": "echo 1\necho 2\necho 6\n"}),
		call("verify", map[string]string{"checks": `["sh calc.sh > out.json && grep -q 6 out.json"]`}),
		"Done.\n\nChecked: sh calc.sh wrote 6.",
	}, &seen)
	defer srv.Close()
	a, _ := snapTestAgent(t, srv.URL, &recUI{})
	a.cfg.Checks, a.env.Checks = nil, nil
	a.Run(context.Background(), "write calc.sh")
	if len(seen) != 3 || len(proofNotes(seen)) != 0 || a.State().Unverified() {
		t.Fatalf("proven by its verify: %d calls, asks %q, unverified %v", len(seen), proofNotes(seen), a.State().Unverified())
	}
}

// A project's check that writes a page (a build into dist/ where nothing
// ignores it) does not ask for the pictures again once they were taken,
// and pictures the model saved in the project are no change: read, they
// count as its screenshots.
func TestBuildOutputAndOwnPicturesAreNoChange(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
		"Done.",
		call("run_shell_command", map[string]string{"command": "cp pics/wide.png shot-wide.png && cp pics/phone.png shot-phone.png"}),
		call("read_file", map[string]string{"file_path": "shot-wide.png"}),
		call("read_file", map[string]string{"file_path": "shot-phone.png"}),
		"1280: seen: the shop's name; wrong: none; missing: none\n390: seen: the shop's name; wrong: none; missing: none\n\nDone. Checked: both widths.",
		"Never sent.",
	}, &seen)
	defer srv.Close()
	a, root := snapTestAgent(t, srv.URL, &recUI{})
	a.cfg.Checks, a.env.Checks = []string{"cp index.html dist.html"}, []string{"cp index.html dist.html"}
	writePicture(t, filepath.Join(root, "pics", "wide.png"), 1280, 800)
	writePicture(t, filepath.Join(root, "pics", "phone.png"), 390, 844)
	a.Run(context.Background(), "make a page for the shop")
	if len(seen) != 6 || len(proofNotes(seen)) != 1 || a.State().Unverified() {
		t.Fatalf("one ask for the pictures, then verified: %d calls, asks %q, unverified %v", len(seen), proofNotes(seen), a.State().Unverified())
	}
}

// A file the turn made and deleted again (a scratch test after the proof)
// is no change: the work stays proven.
func TestDeletedScratchIsNoChange(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "t.sh", "content": "echo x\necho y\necho z\necho w\necho v\n"}),
		call("verify", map[string]string{"checks": `["sh t.sh | grep -q x"]`}),
		call("run_shell_command", map[string]string{"command": "rm t.sh"}),
		"Done.\n\nChecked: sh t.sh printed x.",
	}, &seen)
	defer srv.Close()
	a, _ := snapTestAgent(t, srv.URL, &recUI{})
	a.cfg.Checks, a.env.Checks = nil, nil
	a.Run(context.Background(), "try it")
	if len(seen) != 4 || len(proofNotes(seen)) != 0 || a.State().Unverified() {
		t.Fatalf("no change to prove: %d calls, asks %q, unverified %v", len(seen), proofNotes(seen), a.State().Unverified())
	}
}

// A reply that ends by offering more work is no reason to leave the work
// unproven: it is asked for proof, or for the pictures, all the same.
func TestOfferAtTheEndStillAsked(t *testing.T) {
	withScreens(t)
	for _, checks := range [][]string{nil, {"true"}} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{
			call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
			"Done! The page is ready. Want me to add a footer too?\n<next>add a footer</next>",
			"Not verified: no browser here.",
		}, &seen)
		a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
		a.cfg.Checks, a.env.Checks = checks, checks
		a.Run(context.Background(), "make a page for the shop")
		if len(seen) != 3 || len(proofNotes(seen)) != 1 {
			t.Fatalf("checks %v: asked once: %d calls, %q", checks, len(seen), proofNotes(seen))
		}
		srv.Close()
	}
}

// The checks still failing are not said again when their command is not
// installed (nothing the files did: the change is asked for its proof as
// where there are no checks), nor after a trivial change (a typo cannot
// have broken them), nor when the turn changed nothing.
func TestFailingNotSaidAgainWhenNotTheChange(t *testing.T) {
	// A command that is not installed.
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.py", "content": "a = 1\nb = 2\nc = 3\n"}),
		call("verify", nil),
		"Done.",
		"Not verified: kyro-no-such-tool is not installed here.",
		"Never sent.",
	}, &seen)
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	check := "kyro-no-such-tool --check ."
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	a.Run(context.Background(), "write a.py")
	if len(seen) != 4 || failedAgainNotes(seen) != 0 || len(proofNotes(seen)) != 1 {
		t.Fatalf("a missing command: %d calls, %d notes, %d asks for proof", len(seen), failedAgainNotes(seen), len(proofNotes(seen)))
	}
	srv.Close()
	// A typo in a repo whose check fails already.
	seen = nil
	srv = fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "README.md", "content": "# Shop\n\nOpen daily, from nine.\n"}),
		"Fixed the typo.",
		"The check was failing before; I left it.",
		"Never sent.",
	}, &seen)
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.cfg.Checks, a.env.Checks = []string{"false"}, []string{"false"}
	os.WriteFile(filepath.Join(root, "README.md"), []byte("# Shop\n\nOpen dialy, from nine.\n"), 0o644)
	a.State().MarkRead(filepath.Join(root, "README.md"))
	a.Run(context.Background(), "fix the typo in the README")
	if len(seen) != 3 || failedAgainNotes(seen) != 0 {
		t.Fatalf("a typo: %d calls, %d notes", len(seen), failedAgainNotes(seen))
	}
	// A later question, where the model runs verify to look at the
	// failure, is answered.
	before := len(seen)
	a.Run(context.Background(), "why does it fail?")
	if failedAgainNotes(seen) != 0 || len(seen) != before+1 {
		t.Fatalf("a question: %d calls, %d notes", len(seen)-before, failedAgainNotes(seen))
	}
	srv.Close()
}

// The workflow's final checks failed and stopped it: the model reports
// the failure and fixes nothing, and is not told to fix the cause.
func TestFinalChecksStoppedNotToldToFix(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.py", "content": "a = 1\nb = 2\nc = 3\n"}),
		call("verify", nil),
		call("workflow", map[string]string{"action": "advance", "phase": "final_checks", "result": "fixed a.py"}),
		call("verify", nil),
		"The final checks failed: the check failed.",
		"Never sent.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	// The check passes once, for the fix, and fails in the final checks.
	flag := filepath.ToSlash(filepath.Join(t.TempDir(), "ran.flag"))
	check := "test ! -f " + flag + " && touch " + flag
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	now := time.Now()
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "fix", Started: now, Results: map[string]string{},
		PhaseStart: map[string]time.Time{"fix": now}, PhaseEnd: map[string]time.Time{}}
	a.Run(context.Background(), "carry on")
	if _, wf := a.State().Snapshot(); wf == nil || wf.Stopped != tools.FinalChecksFailed {
		for _, r := range seen {
			t.Logf("%d: %.300s", len(r), fmt.Sprint(r[len(r)-1].Content))
		}
		t.Fatal("the final checks failed and stopped the workflow")
	}
	if len(seen) != 5 || failedAgainNotes(seen) != 0 {
		t.Fatalf("the report ends the turn: %d calls, %d notes", len(seen), failedAgainNotes(seen))
	}
}

// Checks that passed on the files as they are are not run again for a
// turn whose only want is the pictures: the next turn's end asks nothing
// of a question, and runs nothing.
func TestOnlyPicturesMissingRunsNothing(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
		"Done.",
		"Not verified: no browser here.",
		"A heading and a line.",
	}, &seen)
	defer srv.Close()
	a, _ := snapTestAgent(t, srv.URL, &recUI{})
	count := filepath.ToSlash(filepath.Join(t.TempDir(), "ran.count"))
	check := "echo x >> " + count
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	a.Run(context.Background(), "make a page for the shop")
	a.Run(context.Background(), "what is on the page?")
	if b, _ := os.ReadFile(count); strings.Count(string(b), "x") != 1 {
		t.Fatalf("the checks ran %d times", strings.Count(string(b), "x"))
	}
	if len(seen) != 4 || len(proofNotes(seen)) != 1 {
		t.Fatalf("one ask, in the first turn: %d calls, %q", len(seen), proofNotes(seen))
	}
}

// A trivial change to a page, proven, leaves no screen to picture: a
// later change with no screen is asked for nothing.
func TestProvenTrivialScreenForgotten(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("read_file", map[string]string{"file_path": "style.css"}),
		call("edit", map[string]string{"file_path": "style.css", "old_string": "colour: red", "new_string": "color: red"}),
		"Fixed the typo.",
		call("write_file", map[string]string{"file_path": "util.py", "content": "def add(a, b):\n    return a + b\n\nX = 1\n"}),
		"Done.\n\nChecked: the project's check passed.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "style.css"), []byte("body {\n  margin: 0;\n}\nh1 {\n  colour: red;\n}\n"), 0o644)
	a.Run(context.Background(), "fix the typo in style.css")
	a.Run(context.Background(), "add util.py")
	if len(seen) != 5 || len(proofNotes(seen)) != 0 || a.State().Unverified() {
		t.Fatalf("nothing to picture: %d calls, %q", len(seen), proofNotes(seen))
	}
}

// A turn's own change is told apart from an earlier turn's unproven one:
// a one-line fix of a file the last turn made is trivial.
func TestTurnTrivialApartFromEarlierTurns(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "app.py", "content": "import sys\n\nprint(int(sys.argv[1]) - int(sys.argv[2]))\n"}),
		"Done.",
		"Not verified: Python is not installed here.",
		call("read_file", map[string]string{"file_path": "app.py"}),
		call("edit", map[string]string{"file_path": "app.py", "old_string": ") - int(", "new_string": ") + int("}),
		"Fixed the sign.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.cfg.Checks, a.env.Checks = nil, nil
	a.Run(context.Background(), "write app.py")
	a.Run(context.Background(), "it should add")
	if len(seen) != 6 || len(proofNotes(seen)) != 1 {
		t.Fatalf("the one-line fix is asked nothing: %d calls, %q", len(seen), proofNotes(seen))
	}
}

// A turn that only looked, with nothing at work beside it, changed no
// file: what the user saved meanwhile in their editor is theirs, and is
// neither checked nor called the model's change.
func TestUserSaveDuringAQuestionIsNotTheModels(t *testing.T) {
	var seen [][]provider.Message
	inner := fakeQwen(t, []string{
		call("read_file", map[string]string{"file_path": "README.md"}),
		"It says hello.",
	}, &seen)
	defer inner.Close()
	var root string
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n++; n == 2 { // after the turn's snapshot, while the model reads
			os.WriteFile(filepath.Join(root, "user.py"), []byte("def half(\n    x\n"), 0o644)
		}
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ui := &recUI{}
	a, dir := snapTestAgent(t, srv.URL, ui)
	root = dir
	os.WriteFile(filepath.Join(root, "README.md"), []byte("hello\n"), 0o644)
	a.cfg.Checks, a.env.Checks = []string{"false"}, []string{"false"}
	a.Run(context.Background(), "what does the README say?")
	if len(seen) != 2 || autoRuns(ui) != 0 || a.State().Unverified() {
		t.Fatalf("a question is answered: %d calls, %d check runs, unverified %v", len(seen), autoRuns(ui), a.State().Unverified())
	}
}
