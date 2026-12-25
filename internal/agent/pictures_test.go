package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// toolTexts are the results of the tools a request sent back, in order.
func toolTexts(req []provider.Message) []string {
	var out []string
	for _, m := range req {
		if m.Role == "tool" {
			out = append(out, fmt.Sprint(m.Content))
		}
	}
	return out
}

// Pictures taken together are counted together: what is left to take is
// said once all of a reply's calls have run. A reply that goes on from
// them without writing what it saw is told so once, and the pictures count
// once a reply holds seen, wrong and missing for each width: one that
// calls them clean is no review. The turn's end lists them as taken.
func TestPicturesReviewedInTheTurn(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	page := "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"
	review := "1280: seen: the name and hours; wrong: none; missing: none\n390: seen: the name, stacked; wrong: none; missing: none\n\nChecked: both pictures, #1 and #2."
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": page}),
		call("run_shell_command", map[string]string{"command": "cp pics/wide.png s1.png && cp pics/phone.png s2.png"}),
		call("read_file", map[string]string{"file_path": "s1.png"}) + "\n" + call("read_file", map[string]string{"file_path": "s2.png"}),
		"Desktop and phone both look clean.\n" + call("read_file", map[string]string{"file_path": "index.html"}),
		"Still clean.\n" + call("read_file", map[string]string{"file_path": "index.html"}),
		review,
		"Never sent.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.cfg.Checks, a.env.Checks = nil, nil
	writePicture(t, filepath.Join(root, "pics", "wide.png"), 1280, 800)
	writePicture(t, filepath.Join(root, "pics", "phone.png"), 390, 844)
	a.Run(context.Background(), "make a page for the shop")
	if len(seen) != 6 || a.State().Unverified() || len(proofNotes(seen)) != 0 {
		t.Fatalf("the review proves it, with no ask: %d calls, asks %q, unverified %v", len(seen), proofNotes(seen), a.State().Unverified())
	}
	batch := toolTexts(seen[3])
	if n := len(batch); n < 2 || strings.Contains(batch[n-2], "Still to take") || strings.Contains(batch[n-1], "Still to take") ||
		!strings.Contains(batch[n-1], "That is every picture needed after your last change") || !strings.Contains(batch[n-2], "write for it seen:") {
		t.Fatalf("the pictures of one reply: %q", batch)
	}
	// The two pictures are read side by side: either may be #1.
	told := func(req []provider.Message) bool {
		texts := toolTexts(req)
		last := texts[len(texts)-1]
		return strings.Contains(last, "You went on without writing what you saw in #") && strings.Contains(last, " s1.png 1280×800") && strings.Contains(last, " s2.png 390×844")
	}
	if !told(seen[4]) || told(seen[5]) {
		t.Fatal("going on without the list is told once")
	}
	var end Event
	for _, e := range ui.events {
		if e.Kind == EvTurnEnd {
			end = e
		}
	}
	if got := strings.Join(end.Pictures, " | "); len(end.Pictures) != 2 || !strings.Contains(got, " s1.png 1280×800") || !strings.Contains(got, " s2.png 390×844") || end.Unverified {
		t.Fatalf("the turn's end lists the pictures: %q", end.Pictures)
	}
}

// A review that names something wrong makes its pictures no proof: the
// agent is told so once, with what to do, and a reply that says the work
// is not verified ends the turn after the one ask for proof.
func TestReviewWithAFaultIsNoProof(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
		call("run_shell_command", map[string]string{"command": "cp pics/wide.png s1.png && cp pics/phone.png s2.png"}),
		call("read_file", map[string]string{"file_path": "s1.png"}) + "\n" + call("read_file", map[string]string{"file_path": "s2.png"}),
		"1280: seen: the name; wrong: none; missing: none\n390: seen: the name; wrong: a gap above the button; missing: none\n" + call("read_file", map[string]string{"file_path": "index.html"}),
		"Made the page.\n\nNot verified: the phone picture shows a gap above the button.",
		"Made the page.\n\nNot verified: the phone picture shows a gap above the button.",
		"Never sent.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.cfg.Checks, a.env.Checks = nil, nil
	writePicture(t, filepath.Join(root, "pics", "wide.png"), 1280, 800)
	writePicture(t, filepath.Join(root, "pics", "phone.png"), 390, 844)
	a.Run(context.Background(), "make a page for the shop")
	if len(seen) != 6 || !a.State().Unverified() {
		t.Fatalf("a fault named is no proof, and Not verified: ends the turn: %d calls, unverified %v", len(seen), a.State().Unverified())
	}
	texts := toolTexts(seen[4])
	if last := texts[len(texts)-1]; !strings.Contains(last, "Your review names something wrong or missing in #1 and #2, so they are no proof: fix it and picture it again, or end your reply with \"Not verified:\"") {
		t.Fatalf("told: %s", last)
	}
}

// Without that list the pictures prove nothing: the reply that ends the
// turn is asked once to write it, not to take them again.
func TestUnreviewedPicturesAskedAtTheEnd(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
		call("run_shell_command", map[string]string{"command": "cp pics/wide.png s1.png && cp pics/phone.png s2.png"}),
		call("read_file", map[string]string{"file_path": "s1.png"}) + "\n" + call("read_file", map[string]string{"file_path": "s2.png"}),
		"Both widths look clean.",
		"1280: seen: the name; wrong: none; missing: none\n390: seen: the name; wrong: none; missing: none\n\nChecked: #1 and #2.",
		"Never sent.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	writePicture(t, filepath.Join(root, "pics", "wide.png"), 1280, 800)
	writePicture(t, filepath.Join(root, "pics", "phone.png"), 390, 844)
	a.Run(context.Background(), "make a page for the shop")
	notes := proofNotes(seen)
	if len(seen) != 5 || len(notes) != 1 || a.State().Unverified() {
		t.Fatalf("one ask for the list, then verified: %d calls, asks %q", len(seen), notes)
	}
	if n := notes[0]; !strings.Contains(n, "its pictures are taken but not reviewed: #") || !strings.Contains(n, " s1.png 1280×800") || !strings.Contains(n, " s2.png 390×844") || strings.Contains(n, "picture it after your last change") {
		t.Fatalf("the ask: %s", n)
	}
}

// The reply that ends a change's turn ends with its "Checked:" block: one
// that goes on after it is asked once to put it last, with the pictures as
// they were taken, and one with none is asked once for it; one with it
// last, or that says what it checked in its words (checks that passed),
// is not asked.
func TestCheckedBlockLast(t *testing.T) {
	for _, c := range []struct {
		reply     string
		has, last bool
	}{
		{"Done.\n\nChecked:\n- verify: 3 passed\n- #1 / 1280×800: the form\n\n  and its labels", true, true},
		{"Checked: verify passed;\nthe pictures #1 and #2.", true, true},
		{"**Checked**\n1. go test ./... passed\n2. go vet ./... clean", true, true},
		{"Not verified: no browser here.", true, true},
		{"Made app.py.\n\nChecked:\n- `python app.py` printed:\n\n```\n1\n\n2\n```", true, true},
		{"**Checked:**\n\n| check | result |\n|---|---|\n| verify | passed |", true, true},
		{"Checked:\n- verify passed\n\n```\nphp -S localhost:8000\n```\n\nRun it so.", true, false},
		{"Checked:\n- verify passed\n\nRun it with php -S localhost:8000.", true, false},
		{"## Checked\nverify passed\n\n## Notes\nmessages.json was reset.", true, false},
		{"Done. Checked with screenshots at both widths.", false, false},
		{"All good.", false, false},
	} {
		if has, last := checkedLast(c.reply); has != c.has || last != c.last {
			t.Errorf("%q: has %v last %v, want %v %v", c.reply, has, last, c.has, c.last)
		}
	}
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "app.py", "content": "print(1)\nprint(2)\nprint(3)\n"}),
		"Checked:\n- verify: true passed\n\nRun it with python app.py.",
		"Run it with python app.py.\n\nChecked:\n- verify: true passed",
		"Never sent.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.Run(context.Background(), "make app.py")
	if len(seen) != 3 || !strings.HasPrefix(lastText(seen[2]), "[Kyro] Your reply goes on after its \"Checked:\" or \"Not verified:\" block: write it again with that block last") {
		t.Fatalf("asked once to put it last: %d calls: %s", len(seen), lastText(seen[len(seen)-1]))
	}
	for _, reply := range []string{"Made app.py.\n\nChecked:\n- `python app.py` printed:\n\n```\n1\n2\n3\n```", "Made app.py; checked: python app.py printed 1, 2 and 3.", "Made app.py; the project's checks passed."} {
		seen = nil
		srv2 := fakeQwen(t, []string{
			call("write_file", map[string]string{"file_path": "app.py", "content": "print(1)\nprint(2)\nprint(3)\n"}),
			reply,
			"Never sent.",
		}, &seen)
		defer srv2.Close()
		b, _ := newTestAgent(t, srv2.URL, permission.Full, &recUI{}, true)
		b.Run(context.Background(), "make app.py")
		if len(seen) != 2 {
			t.Fatalf("a reply that ends with its block, or says what it checked, is not asked for it: %d calls: %q", len(seen), reply)
		}
	}
	seen = nil
	srv3 := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "app.py", "content": "print(1)\nprint(2)\nprint(3)\n"}),
		"Made app.py.",
		"Made app.py.",
		"Never sent.",
	}, &seen)
	defer srv3.Close()
	c, _ := newTestAgent(t, srv3.URL, permission.Full, &recUI{}, true)
	c.Run(context.Background(), "make app.py")
	if len(seen) != 3 || !strings.HasPrefix(lastText(seen[2]), "[Kyro] Your reply ends the turn without a \"Checked:\" or \"Not verified:\" block: write it again, ending with that block.") {
		t.Fatalf("a reply with no block is asked for it once: %d calls: %s", len(seen), lastText(seen[len(seen)-1]))
	}
}

// The list is asked for once: a reply still without it is told the work is
// unproven, and one that says so ends the turn.
func TestPictureReviewAskedOnce(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
		call("run_shell_command", map[string]string{"command": "cp pics/wide.png s1.png && cp pics/phone.png s2.png"}),
		call("read_file", map[string]string{"file_path": "s1.png"}) + "\n" + call("read_file", map[string]string{"file_path": "s2.png"}),
		"Both widths look clean.",
		"They are clean.",
		"Not verified: I did not write what the pictures show.",
		"Never sent.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	writePicture(t, filepath.Join(root, "pics", "wide.png"), 1280, 800)
	writePicture(t, filepath.Join(root, "pics", "phone.png"), 390, 844)
	a.Run(context.Background(), "make a page for the shop")
	if len(seen) != 6 || len(proofNotes(seen)) != 1 || !a.State().Unverified() {
		t.Fatalf("one ask for the list, then the note on unproven work: %d calls, asks %q", len(seen), proofNotes(seen))
	}
	if last := lastText(seen[5]); !strings.Contains(last, "the work is not proven: its checks passed, but the review of #") || !strings.Contains(last, "are still to take or write") {
		t.Fatalf("the note: %s", last)
	}
}

// A reply that goes on from its pictures without writing what it saw in
// them is told once; one that goes on so again has its verify refused,
// naming the pictures, and its next text with the review lets it run: one
// exchange, and Kyro's own checks at the end run as ever.
func TestReviewOwedRefusesVerify(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	review := "#1: seen: the name and hours; wrong: none; missing: none\n#2: seen: the name, stacked; wrong: none; missing: none"
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
		call("run_shell_command", map[string]string{"command": "cp pics/wide.png s1.png && cp pics/phone.png s2.png"}),
		call("read_file", map[string]string{"file_path": "s1.png"}) + "\n" + call("read_file", map[string]string{"file_path": "s2.png"}),
		"Desktop and phone both look clean.\n" + call("read_file", map[string]string{"file_path": "index.html"}),
		"Running the checks now.\n" + call("verify", map[string]string{"checks": `["grep -c Shop index.html | grep -qx 1 && echo ok | grep -q ok"]`}),
		review + "\n" + call("verify", map[string]string{"checks": `["grep -c Shop index.html | grep -qx 1 && echo ok | grep -q ok"]`}),
		"Made the page.\n\nChecked: verify passed; #1 and #2 reviewed.",
		"Never sent.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	writePicture(t, filepath.Join(root, "pics", "wide.png"), 1280, 800)
	writePicture(t, filepath.Join(root, "pics", "phone.png"), 390, 844)
	a.Run(context.Background(), "make a page for the shop")
	if len(seen) != 7 {
		t.Fatalf("one refusal, then the review and verify: %d calls", len(seen))
	}
	refused := toolTexts(seen[5])
	if got := refused[len(refused)-1]; !strings.HasPrefix(got, "Not run: you went on twice without writing what you saw in #") || !strings.Contains(got, " s1.png 1280×800") || !strings.Contains(got, " s2.png 390×844") || !strings.HasSuffix(got, "then call verify again.") {
		t.Fatalf("verify refused: %s", got)
	}
	ran := toolTexts(seen[6])
	if got := ran[len(ran)-1]; strings.Contains(got, "Not run") || !strings.Contains(got, "PASS") {
		t.Fatalf("verify runs once the review is written: %s", got)
	}
	if a.State().Unverified() {
		t.Fatal("proven by the review and verify")
	}
}

// A review the model writes while it thinks counts as one it writes in
// its words: nothing is told or refused, and no more is asked.
func TestReviewInReasoningCounts(t *testing.T) {
	withScreens(t)
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "index.html", "content": "<!doctype html>\n<h1>Shop</h1>\n<p>Open daily.</p>\n"}),
		call("run_shell_command", map[string]string{"command": "cp pics/wide.png s1.png && cp pics/phone.png s2.png"}),
		call("read_file", map[string]string{"file_path": "s1.png"}) + "\n" + call("read_file", map[string]string{"file_path": "s2.png"}),
		"<think>Kyro wants seen:, wrong: and missing: for each.\n#1 seen: the name and hours. wrong: none. missing: none.\n#2 seen: the name, stacked. wrong: none. missing: none.</think>\nBoth look right.\n" + call("verify", map[string]string{"checks": `["grep -c Shop index.html | grep -qx 1 && echo ok | grep -q ok"]`}),
		"Made the page.\n\nChecked: verify passed; #1 and #2 reviewed.",
		"Never sent.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	writePicture(t, filepath.Join(root, "pics", "wide.png"), 1280, 800)
	writePicture(t, filepath.Join(root, "pics", "phone.png"), 390, 844)
	a.Run(context.Background(), "make a page for the shop")
	texts := toolTexts(seen[4])
	if len(seen) != 5 || a.State().Unverified() || len(proofNotes(seen)) != 0 || strings.Contains(texts[len(texts)-1], "went on") || !strings.Contains(texts[len(texts)-1], "PASS") {
		t.Fatalf("reviewed while it thought: %d calls, unverified %v: %s", len(seen), a.State().Unverified(), texts[len(texts)-1])
	}
}
