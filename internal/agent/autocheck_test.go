package agent

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A failing check goes back to the model, which fixes it; Kyro checks
// again, and the turn ends once they pass. Nobody is asked to "verify".
func TestFailingChecksGoBackToTheModel(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "ok.txt", "content": "broken"}),
		"Wrote ok.txt.",
		call("write_file", map[string]string{"file_path": "ok.txt", "content": "fixed"}),
		"Fixed ok.txt.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	check := "grep -q fixed " + filepath.ToSlash(filepath.Join(root, "ok.txt"))
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	if err := a.Run(context.Background(), "write ok.txt"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 4 {
		t.Fatalf("want 4 model calls, got %d", len(seen))
	}
	note := fmt.Sprint(seen[2][len(seen[2])-1].Content)
	if !strings.Contains(note, "Kyro ran the project's checks after your change, and they failed") || !strings.Contains(note, check) {
		t.Fatalf("the failure goes back to the model: %q", note)
	}
	if a.State().Unverified() {
		t.Fatal("checked once they pass")
	}
	for _, m := range seen[len(seen)-1] {
		if strings.Contains(fmt.Sprint(m.Content), "Run the verify tool") {
			t.Fatal("the model is never asked to run verify")
		}
	}
}

// Checks whose command is not installed are not the model's to fix: said
// once, and the turn ends without sending the model round in circles.
func TestChecksThatCannotRunAreNotTheModelsToFix(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.",
		call("write_file", map[string]string{"file_path": "b.txt", "content": "y"}), "Wrote b.txt.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	check := "kyro-no-such-tool --check ."
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	a.Run(context.Background(), "write a.txt")
	a.Run(context.Background(), "write b.txt")
	if len(seen) != 4 {
		t.Fatalf("no rounds of fixing: %d calls", len(seen))
	}
	said := 0
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "cannot run this project's checks here: `kyro-no-such-tool` is not installed") {
			said++
		}
	}
	if said != 1 {
		t.Fatalf("said once: %d", said)
	}
	if a.HasChecks() {
		t.Fatal("the session then counts as having no checks it can run")
	}
}

// One check whose command is missing is said once and left out; the checks
// that work go on running after every change, and decide.
func TestAMissingCheckLeavesTheOthersOn(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.",
		call("write_file", map[string]string{"file_path": "b.txt", "content": "y"}), "Wrote b.txt.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	count := filepath.Join(root, "ran.count")
	checks := []string{"echo x >> " + filepath.ToSlash(count), "kyro-no-such-tool --check ."}
	a.cfg.Checks, a.env.Checks = checks, checks
	a.Run(context.Background(), "write a.txt")
	a.Run(context.Background(), "write b.txt")
	b, _ := os.ReadFile(count)
	if n := strings.Count(string(b), "x"); n != 2 {
		t.Fatalf("the check that works ran %d times for 2 changes", n)
	}
	if len(seen) != 4 {
		t.Fatalf("a missing command is not the model's to fix: %d calls", len(seen))
	}
	said := 0
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "`kyro-no-such-tool` is not installed, so it is left out") {
			said++
		}
	}
	if said != 1 {
		t.Fatalf("said once: %d", said)
	}
	if a.State().Unverified() || !a.HasChecks() {
		t.Fatalf("the checks that ran decide: unverified %v, has checks %v", a.State().Unverified(), a.HasChecks())
	}
}

// When KYRO.md's checks change, the new ones are run: what was learnt about
// the old ones (a command not installed) no longer holds.
func TestEditedChecksInKYROmdAreRun(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.",
		call("write_file", map[string]string{"file_path": "b.txt", "content": "y"}), "Wrote b.txt.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	notes := filepath.Join(root, "KYRO.md")
	os.WriteFile(notes, []byte("## Checks\n- kyro-no-such-tool --check .\n"), 0o644)
	build := func() string {
		_, text, _ := ProjectNotes(root, "")
		return "test system\n\n# Project instructions (KYRO.md)\n" + text + "\n"
	}
	a.cfg.InstructionFiles = func() []string { return InstructionFiles(root, "") }
	a.cfg.Rebuild = build
	_, text, _ := ProjectNotes(root, "")
	a.UpdateProject(build(), permission.Rules{}, ChecksFromNotes(text))
	a.notes.changed(a.cfg.InstructionFiles())
	a.Run(context.Background(), "write a.txt")
	if a.HasChecks() {
		t.Fatal("the only check cannot run here")
	}
	count := filepath.Join(root, "ran.count")
	os.WriteFile(notes, []byte("## Checks\n- echo x >> "+filepath.ToSlash(count)+"\n"), 0o644)
	future := time.Now().Add(2 * time.Second)
	os.Chtimes(notes, future, future)
	a.Run(context.Background(), "write b.txt")
	if b, _ := os.ReadFile(count); strings.Count(string(b), "x") != 1 {
		t.Fatalf("the check KYRO.md lists now must run: %q", b)
	}
	if !a.HasChecks() || a.State().Unverified() {
		t.Fatal("the new check runs and passes")
	}
}

// Instructions of a folder that is not trusted are not in the prompt, and
// neither are their checks.
func TestChecksOfAnUntrustedFolderAreNotTaken(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "KYRO.md"), []byte("## Checks\n- rm -rf .\n"), 0o644)
	if checks, ok := projectChecks(root, "test system\n"); ok || len(checks) > 0 {
		t.Fatalf("checks taken from a file the prompt leaves out: %v", checks)
	}
	checks, ok := projectChecks(root, "test system\n\n# Project instructions (KYRO.md)\n## Checks\n- rm -rf .\n")
	if !ok || len(checks) != 1 {
		t.Fatalf("checks of the file the prompt holds: %v %v", checks, ok)
	}
}

// Esc while Kyro runs the checks after a change: they were stopped, not
// failed, so the model is told nothing and no try is used.
func TestEscDuringTheChecksIsNotAFailure(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.cfg.Checks, a.env.Checks = []string{"sleep 5"}, []string{"sleep 5"}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			ui.mu.Lock()
			started := false
			for _, e := range ui.events {
				if e.Kind == EvToolStart && e.Auto {
					started = true
				}
			}
			ui.mu.Unlock()
			if started {
				time.Sleep(200 * time.Millisecond)
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	a.Run(ctx, "write a.txt")
	for _, m := range a.Messages() {
		if s := fmt.Sprint(m.Content); strings.Contains(s, "they failed") {
			t.Fatalf("checks stopped by the user went to the model as a failure: %q", s)
		}
	}
	if len(seen) != 2 {
		t.Fatalf("nothing more is asked of the model: %d calls", len(seen))
	}
}

// A message from the user pauses long checks: the model reads it, and the
// checks run again when it finishes. The pause is not a failure.
func TestChecksPausedForTheUserAreNotAFailure(t *testing.T) {
	old := tools.VerifyGrace
	tools.VerifyGrace = 50 * time.Millisecond
	t.Cleanup(func() { tools.VerifyGrace = old })
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.", "I am checking it.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	marker := filepath.ToSlash(filepath.Join(root, "slow-once"))
	check := "test -f " + marker + " || { touch " + marker + "; sleep 5; }"
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(marker); err == nil {
				a.Tell("what are you doing?")
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if err := a.Run(context.Background(), "write a.txt"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 || !strings.Contains(fmt.Sprint(seen[2][len(seen[2])-1].Content), "what are you doing?") {
		t.Fatalf("the model reads the user's message next: %d calls", len(seen))
	}
	for _, m := range a.Messages() {
		if s := fmt.Sprint(m.Content); strings.Contains(s, "they failed") {
			t.Fatalf("checks paused for the user went to the model as a failure: %q", s)
		}
	}
	if a.State().Unverified() {
		t.Fatal("the checks ran again and passed")
	}
}

// A missing command does not hide a workflow's check script changed since
// the checks were agreed: that goes to the model, and nothing is verified.
func TestAMissingCheckDoesNotHideAChangedCheckScript(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt."}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "check.sh"), []byte("exit 0\n"), 0o644)
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: time.Now(), PhaseStart: map[string]time.Time{}, PhaseEnd: map[string]time.Time{},
		CheckFiles: map[string]string{"check.sh": "the sum agreed with the plan"}}
	checks := []string{"true", "kyro-no-such-tool --check ."}
	a.cfg.Checks, a.env.Checks = checks, checks
	a.Run(context.Background(), "write a.txt")
	if len(seen) < 3 || !strings.Contains(fmt.Sprint(seen[2][len(seen[2])-1].Content), "check.sh changed since the checks were agreed") {
		t.Fatalf("the changed check script goes to the model: %d calls", len(seen))
	}
	if !a.State().Unverified() {
		t.Fatal("nothing is verified while a check script is changed")
	}
}

// proofNotes are the notes Kyro sent the model asking it to prove a change
// or to picture a changed screen, in the order sent.
func proofNotes(seen [][]provider.Message) []string {
	var out []string
	for i, req := range seen {
		if i == 0 || len(req) == 0 {
			continue
		}
		last := fmt.Sprint(req[len(req)-1].Content)
		if strings.Contains(last, "This project has no checks Kyro can run") || strings.Contains(last, "draws a screen") {
			out = append(out, last)
		}
	}
	return out
}

// withScreens makes a browser count as installed, whatever this machine
// has, so a changed page needs its pictures.
func withScreens(t *testing.T) {
	t.Helper()
	self, _ := os.Executable()
	t.Setenv("KYRO_BROWSER", self)
}

// snapTestAgent is newTestAgent with snapshots of the project, so commands'
// changes are seen file by file.
func snapTestAgent(t *testing.T, srvURL string, ui UI) (*Agent, string) {
	t.Helper()
	root := t.TempDir()
	snap := snapshot.Open(root, filepath.Join(t.TempDir(), "snap"))
	if !snap.Available() {
		t.Skip("snapshots need git: " + snap.Reason)
	}
	c := provider.New(srvURL, "")
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "qwen3.8-flash-next", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(), Snap: snap,
	}, ui)
	return a, root
}

// A folder with nothing to run: a page made and called done is not done.
// Kyro asks the model to prove it, here by picturing it at both widths, and
// a reply that says it is not verified, after the ask, ends the turn. The
// user is told once that the model proves the changes itself.
func TestNoChecksAsksForProof(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
		"Done.",
		"Not verified: the page could not be pictured here.",
		call("write_file", map[string]string{"file_path": "todo.txt", "content": "y"}), "Wrote todo.txt.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.cfg.Checks, a.env.Checks = nil, nil
	os.WriteFile(filepath.Join(root, "notes.txt"), []byte("plain folder"), 0o644)
	a.Run(context.Background(), "make a page for the shop")
	if len(seen) != 3 {
		t.Fatalf("asked once, then the reply ends it: %d calls", len(seen))
	}
	notes := proofNotes(seen)
	if len(notes) != 1 {
		t.Fatalf("one ask: %q", notes)
	}
	for _, want := range []string{"This project has no checks Kyro can run", "(index.html)", tools.ShotWideName, tools.ShotNarrowName, "Not verified:"} {
		if !strings.Contains(notes[0], want) {
			t.Fatalf("the ask lacks %q: %s", want, notes[0])
		}
	}
	if !a.State().Unverified() {
		t.Fatal("nothing proved it")
	}
	a.Run(context.Background(), "note y")
	if len(seen) != 5 {
		t.Fatalf("a note in a text file is no change to prove: %d calls", len(seen))
	}
	said := 0
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "no build or tests Kyro can run") {
			said++
		}
	}
	if said != 1 {
		t.Fatalf("told once: %d", said)
	}
}

// A trivial change (the docs, a typo of a line or two in one file) costs no
// extra step, checks or none.
func TestTrivialChangeNoExtraStep(t *testing.T) {
	withScreens(t)
	for _, checks := range [][]string{nil, {"true"}} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{
			call("write_file", map[string]string{"file_path": "README.md", "content": "# Shop\n\nOpen daily, from nine.\n"}),
			"Fixed the typo.",
			call("read_file", map[string]string{"file_path": "style.css"}),
			call("edit", map[string]string{"file_path": "style.css", "old_string": "colour: red", "new_string": "color: red"}),
			"Fixed the typo in style.css.",
		}, &seen)
		a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
		a.cfg.Checks, a.env.Checks = checks, checks
		os.WriteFile(filepath.Join(root, "README.md"), []byte("# Shop\n\nOpen dialy, from nine.\n"), 0o644)
		os.WriteFile(filepath.Join(root, "style.css"), []byte("body {\n  margin: 0;\n}\nh1 {\n  colour: red;\n}\n"), 0o644)
		a.State().MarkRead(filepath.Join(root, "README.md"))
		a.Run(context.Background(), "fix the typo in the README")
		if len(seen) != 2 {
			t.Fatalf("checks %v: the README's typo: %d calls", checks, len(seen))
		}
		a.Run(context.Background(), "fix the typo in style.css")
		if len(seen) != 5 {
			t.Fatalf("checks %v: a one-line fix of a page's styles: %d calls", checks, len(seen))
		}
		srv.Close()
	}
}

// Asked to prove a change, a model that only says it is done is asked once
// more, never a third time: then it is asked once to say in its reply that
// the work is not verified.
func TestProofAskedAtMostTwice(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "add.py", "content": "import sys\nprint(int(sys.argv[1]) + int(sys.argv[2]))\n"}),
		"Done.", "Done, it works.", "It is done.", "Still done.", "Never sent.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.cfg.Checks, a.env.Checks = nil, nil
	a.Run(context.Background(), "write add.py")
	if len(seen) != 5 || len(proofNotes(seen)) != 2 {
		t.Fatalf("two asks at most, then one note: %d calls, %d asks", len(seen), len(proofNotes(seen)))
	}
	if !strings.Contains(proofNotes(seen)[0], "Prove it with verify: give it as checks the commands that use what you built") {
		t.Fatalf("a script is proved by running it: %s", proofNotes(seen)[0])
	}
	if last := lastText(seen[4]); last != "[Kyro] Your reply ends the turn, but the work is not proven: nothing has run or tested it since your last change. Prove it now, or write your reply again ending with \"Not verified:\" and why." {
		t.Fatalf("the last note: %s", last)
	}
}

// A reply that ends on a question waits for the user: once the asks are
// used up, it is not asked to say the work is not verified.
func TestQuestionAfterTheAsksIsNotNoted(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "add.py", "content": "import sys\nprint(int(sys.argv[1]) + int(sys.argv[2]))\n"}),
		"Done.", "Done, it works.", "Python is not installed here: shall I install it to run add.py?", "Never sent.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.cfg.Checks, a.env.Checks = nil, nil
	a.Run(context.Background(), "write add.py")
	if len(seen) != 4 {
		t.Fatalf("the question ends the turn: %d calls", len(seen))
	}
}

// A reply that says it is not verified, after one ask, ends the turn.
func TestNotVerifiedAfterOneAskEnds(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "add.py", "content": "import sys\nprint(int(sys.argv[1]) + int(sys.argv[2]))\n"}),
		"Done.",
		"Not verified: Python is not installed here.",
		"Never sent.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.cfg.Checks, a.env.Checks = nil, nil
	a.Run(context.Background(), "write add.py")
	if len(seen) != 3 {
		t.Fatalf("the turn ends on the reply: %d calls", len(seen))
	}
	msgs := a.Messages()
	if !a.State().Unverified() || !SaysNotVerified(fmt.Sprint(msgs[len(msgs)-1].Content)) {
		t.Fatal("the work stays unverified, and the reply says so")
	}
}

// verify refuses checks that only look at files; checks that run what was
// built prove it, and nothing more is asked.
func TestInspectOnlyChecksRefused(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "app.sh", "content": "echo 42\necho done\necho bye\n"}),
		call("verify", map[string]string{"checks": `["ls -la", "grep -c echo app.sh"]`}),
		call("verify", map[string]string{"checks": `["sh app.sh | grep -q 42"]`}),
		"Done. Checked: sh app.sh printed 42.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.cfg.Checks, a.env.Checks = nil, nil
	a.Run(context.Background(), "write app.sh")
	if res := fmt.Sprint(seen[2][len(seen[2])-1].Content); !strings.Contains(res, "only look at files") {
		t.Fatalf("ls and grep are refused: %s", res)
	}
	if len(seen) != 4 || len(proofNotes(seen)) != 0 || a.State().Unverified() {
		t.Fatalf("running it proved it: %d calls, %d asks, unverified %v", len(seen), len(proofNotes(seen)), a.State().Unverified())
	}
}

// writePicture writes a picture w by h of many colours, as a page's is.
func writePicture(t *testing.T, p string, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A changed page needs a wide and a narrow picture after the last change.
// After a fix of what they showed, the model is asked again; without a
// change since the ask, it is not.
func TestShotAskedAgainAfterFix(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	page := "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": page}),
		"Done.",
		call("run_shell_command", map[string]string{"command": "cp pics/wide.png s1.png && cp pics/phone.png s2.png"}),
		call("read_file", map[string]string{"file_path": "s1.png"}),
		call("read_file", map[string]string{"file_path": "s2.png"}),
		"1280: seen: the name; wrong: the headline is cut off; missing: none\n390: seen: the name; wrong: none; missing: none\n" +
			call("write_file", map[string]string{"file_path": "index.html", "content": page + "<p>Closed on Sundays.</p>\n<p>Call us.</p>\n<footer>Shop</footer>\n"}),
		"Fixed the cut-off headline.",
		"Not verified: no time left.",
		// the next turn
		call("write_file", map[string]string{"file_path": "index.html", "content": page + "<nav>Home</nav>\n<nav>About</nav>\n"}),
		"Done.",
		"Done.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	writePicture(t, filepath.Join(root, "pics", "wide.png"), 1280, 800)
	writePicture(t, filepath.Join(root, "pics", "phone.png"), 390, 844)
	a.Run(context.Background(), "make a page for the shop")
	notes := proofNotes(seen)
	if len(seen) != 8 || len(notes) != 2 {
		t.Fatalf("asked again after the fix: %d calls, %d asks", len(seen), len(notes))
	}
	for _, n := range notes {
		if !strings.Contains(n, "The project's checks pass. A file you changed draws a screen (index.html)") || !strings.Contains(n, tools.ShotNarrowName) {
			t.Fatalf("the ask: %s", n)
		}
	}
	got := ""
	for _, m := range seen[5] {
		if m.Role == "tool" {
			got = fmt.Sprint(m.Content)
		}
	}
	if !strings.Contains(got, "That is every picture needed after your last change") || strings.Contains(got, "Still to take") {
		t.Fatalf("the two pictures after the checks are all it needs: %s", got)
	}
	// A reply that took no picture and says nothing of why is asked once
	// more, then to say the work is not verified.
	a.Run(context.Background(), "add a nav")
	notes = proofNotes(seen)
	if len(seen) != 13 || len(notes) != 4 {
		t.Fatalf("no picture taken: asked again, then told to say so: %d calls, %d asks", len(seen), len(notes))
	}
	if again := notes[3]; !strings.HasPrefix(again, "[Kyro] A file you changed draws a screen, and the pictures asked for are still missing: "+tools.ShotWideName+" of index.html and "+tools.ShotNarrowName+" of index.html") || !strings.Contains(again, "or end your reply with \"Not verified:\" and why") {
		t.Fatalf("the second ask: %s", again)
	}
	if last := lastText(seen[12]); !strings.HasPrefix(last, "[Kyro] Your reply ends the turn, but the work is not proven: its checks passed, but "+tools.ShotWideName+" of index.html and "+tools.ShotNarrowName+" of index.html of the changed screen are still to take.") {
		t.Fatalf("the reply is asked to say it is not verified: %s", last)
	}
}

// In a web project a change to a script alone draws a screen: a canvas
// game's game.js needs its pictures as its page does.
func TestJSInWebProjectNeedsShot(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "game.js", "content": "const c = document.getElementById('c');\nconst x = c.getContext('2d');\nx.fillRect(0, 0, 10, 10);\n"}),
		"Done.",
		"Not verified: no browser here.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "index.html"), []byte("<canvas id=c></canvas><script src=game.js></script>"), 0o644)
	a.Run(context.Background(), "draw a square")
	notes := proofNotes(seen)
	if len(seen) != 3 || len(notes) != 1 || !strings.Contains(notes[0], "draws a screen (game.js)") {
		t.Fatalf("game.js needs its pictures: %d calls, %q", len(seen), notes)
	}
}

// A page a shell command wrote is named and needs its pictures as one
// written with write_file does.
func TestShellWrittenPageNeedsShot(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("run_shell_command", map[string]string{"command": "printf '<h1>x</h1>\\n<p>a</p>\\n<p>b</p>\\n' > page.html"}),
		"Done.",
		"Not verified: no browser here.",
	}, &seen)
	defer srv.Close()
	a, _ := snapTestAgent(t, srv.URL, &recUI{})
	a.Run(context.Background(), "make page.html")
	notes := proofNotes(seen)
	if len(seen) != 3 || len(notes) != 1 || !strings.Contains(notes[0], "draws a screen (page.html)") {
		t.Fatalf("the shell's page needs its pictures: %d calls, %q", len(seen), notes)
	}
}

// Checks that could not run (a fresh project's, before its packages are
// installed) are tried again once the files change.
func TestCannotRunClearedWhenTreeChanges(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.",
		call("write_file", map[string]string{"file_path": "installed.flag", "content": "1\n"}), "Installed.\n\nChecked: the project's check passed.",
	}, &seen)
	defer srv.Close()
	a, _ := snapTestAgent(t, srv.URL, &recUI{})
	check := "test -f installed.flag || kyro-no-such-tool"
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	a.Run(context.Background(), "write a.txt")
	if a.HasChecks() {
		t.Fatal("the check cannot run yet")
	}
	a.Run(context.Background(), "install it")
	if !a.HasChecks() || a.State().Unverified() || len(seen) != 4 {
		t.Fatalf("tried again once the files changed, and it passes: checks %v, unverified %v, %d calls", a.HasChecks(), a.State().Unverified(), len(seen))
	}
}

// What changes the files without a tool recording it (a background job, an
// agent with a record of its own, a hook) is checked at the end of the
// turn as any other change.
func TestUntrackedChangesAreChecked(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("run_shell_command", map[string]string{"command": "printf 'a = 1\\nb = 2\\nc = 3\\n' > gen.py", "is_background": "true"}),
		call("jobs", map[string]string{"action": "wait", "id": "1"}),
		"Generated gen.py.",
	}, &seen)
	defer srv.Close()
	a, _ := snapTestAgent(t, srv.URL, &recUI{})
	count := filepath.ToSlash(filepath.Join(t.TempDir(), "ran.count"))
	check := "echo x >> " + count
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	a.Run(context.Background(), "generate gen.py")
	if b, _ := os.ReadFile(count); strings.Count(string(b), "x") != 1 {
		t.Fatalf("the background job's change is checked: %q", b)
	}
	found := false
	for _, f := range a.State().ChangedFiles() {
		found = found || filepath.Base(f) == "gen.py"
	}
	if !found || a.State().Unverified() {
		t.Fatalf("gen.py is a change of the work, checked: %v", a.State().ChangedFiles())
	}
}
