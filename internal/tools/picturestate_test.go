package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// pageWork is a project whose files changed as written: each a page, a
// style sheet or a script, with its body.
func pageWork(t *testing.T, files map[string]string) (*Env, string) {
	t.Helper()
	root := t.TempDir()
	env := &Env{Root: root, TmpDir: t.TempDir(), State: NewState()}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		p := filepath.Join(root, name)
		os.WriteFile(p, []byte(files[name]), 0o644)
		markFile(env, p, nil, fileHead(p), true)
	}
	env.State.inRoot(root)
	return env, root
}

// A style sheet and a script are pictured by the pages that load them: a
// page of its own asks for its own pictures once, never for those of "any
// page" beside them; where no page changed, they ask for any page's, once.
func TestStylesPicturedByTheirPage(t *testing.T) {
	withBrowser(t, true)
	env, _ := pageWork(t, map[string]string{
		"index.html": `<!doctype html><link rel="stylesheet" href="style.css"><h1>Harbour Beans</h1><script src="app.js"></script>`,
		"style.css":  "body{margin:0}\n.hero{display:flex}\n",
		"app.js":     "document.title = 'x';\n",
	})
	s := env.State
	want := []string{ShotWideName + " of index.html", ShotNarrowName + " of index.html"}
	if got := s.ShotsMissing(); !slices.Equal(got, want) {
		t.Fatalf("missing: %q", got)
	}
	before := s.now()
	s.AddPicture(Pic{Address: "http://localhost:8262/", Place: "/", W: 1280, H: 800, Full: true})
	if got := s.PictureStanding("", before); got != "Still to take after your last change: "+ShotNarrowName+" of index.html." {
		t.Fatalf("still to take: %q", got)
	}
	css, _ := pageWork(t, map[string]string{"style.css": "body{margin:0}\n.hero{display:flex}\n"})
	if got := css.State.ShotsMissing(); !slices.Equal(got, []string{ShotWideName, ShotNarrowName}) {
		t.Fatalf("a style sheet alone: %q", got)
	}
}

// What a picture shows the page brought to is a screen of its own when a
// click (not on a link, a field or a list) or Enter brought it there.
func TestScreenAct(t *testing.T) {
	for act, want := range map[string]bool{
		`click on button "Send message"`:                      true,
		`click on checkbox "Done"`:                            true,
		`click on e12`:                                        true,
		`press Enter in field "Title"`:                        true,
		`type "milk" into field "Item" and press Enter`:       true,
		`click on link "Menu"`:                                false,
		`click on email field "Email"`:                        false,
		`click on field "Name"`:                               false,
		`click on list "Colour"`:                              false,
		`type "not-an-email" into email field "Email"`:        false,
		`press ArrowLeft`:                                     false,
		`select "Dark blue" in list "Colour"`:                 false,
		`scroll down`:                                         false,
		`press Enter`:                                         true,
		`click on menu item "Settings"`:                       true,
		`type "a@b.c" into email field "Email" and press Tab`: false,
	} {
		if got := screenAct(act) != ""; got != want {
			t.Errorf("%q: %v", act, got)
		}
	}
}

// A form's error and its thanks, pictured wide, are screens of their own,
// before or after the page as it loads had its pictures: each needs a
// narrow picture of its state (the same, else one the same click brought,
// else any), and each is reviewed as a picture of its own; the work is
// proven once they are. A changed page with a form that no picture shows
// sent is asked once to be sent bad and good.
func TestPageStatesNeedBothWidths(t *testing.T) {
	withBrowser(t, true)
	const send = `click on button "Send"`
	for _, first := range []bool{true, false} { // the page as it loads pictured and reviewed first, or last
		env, _ := pageWork(t, map[string]string{
			"index.php": "<!doctype html>\n<form method=\"post\"><input name=\"email\">\n<button>Send</button></form>\n",
		})
		s := env.State
		shoot := func(w int, state, act string) Pic {
			before := s.now()
			p := s.AddPicture(Pic{Address: "http://localhost:8592/index.php", Place: "/index.php", W: w, H: 800, Full: true, State: state, Act: act})
			if note := s.PictureStanding("", before); strings.Contains(note, "has a form") != (first && p.N == 1) {
				t.Fatalf("#%d: the form is asked of once, before any picture shows it sent: %q", p.N, note)
			}
			return p
		}
		loaded := func() {
			shoot(1280, "", "")
			shoot(390, "", "")
		}
		if first {
			loaded()
			if s.ReviewPictures("", reviewed+"\n"+reviewed); len(s.ShotsMissing())+len(s.ShotsUnreviewed()) != 0 {
				t.Fatalf("the page as loaded, at both widths: %v", s.ShotsMissing())
			}
		}
		bad := shoot(1280, `after type "x" into field "email", `+send, send)
		good := shoot(1280, `after type "a@b.c" into field "email", `+send, send)
		if !first {
			loaded()
		}
		s.RecordChecks(true, "", "test passed")
		want := []string{
			fmt.Sprintf("%s of index.php as it is in #%d (after %s)", ShotNarrowName, bad.N, send),
			fmt.Sprintf("%s of index.php as it is in #%d (after %s)", ShotNarrowName, good.N, send),
		}
		if got := s.ShotsMissing(); !s.Unverified() || !slices.Equal(got, want) {
			t.Fatalf("first %v: each state wide needs its narrow picture: missing %q", first, got)
		}
		before := s.now()
		s.AddPicture(Pic{Address: "http://localhost:8592/index.php", Place: "/index.php", W: 390, H: 844, Full: true, State: good.State, Act: send})
		if got := s.PictureStanding("", before); !strings.Contains(got, "Still to take after your last change: "+want[0]+".") || !strings.Contains(got, "browser viewport keeps the page as it is") {
			t.Fatalf("first %v: the thanks at 390 is #%d's: %q", first, good.N, got)
		}
		s.AddPicture(Pic{Address: "http://localhost:8592/index.php", Place: "/index.php", W: 390, H: 844, Full: true, State: `after click on e9, ` + send, Act: send})
		if got := s.ShotsMissing(); len(got) != 0 || len(s.ShotsUnreviewed()) < 4 {
			t.Fatalf("first %v: both states at both widths, to review: missing %q, unreviewed %q", first, got, s.ShotsUnreviewed())
		}
		if s.ReviewPictures("", strings.Repeat(reviewed+"\n", 3)); !s.Unverified() {
			t.Fatalf("first %v: three reviews of four screens", first)
		}
		if s.ReviewPictures("", strings.Repeat(reviewed+"\n", 6)); s.Unverified() || s.ShotsOwed() {
			t.Fatalf("first %v: every state at both widths, reviewed: %s", first, s.PicturesOwed())
		}
	}
	// A list pictured wide after an add and narrow after a delete has a
	// state at each width: nothing more to take.
	env, _ := pageWork(t, map[string]string{"index.html": "<!doctype html>\n<form><input name=\"title\">\n<button>Add</button></form>\n"})
	s := env.State
	s.AddPicture(Pic{Address: "http://localhost:8923/", Place: "/", W: 1280, H: 800, Full: true, State: `after click on button "Add"`, Act: `click on button "Add"`})
	s.AddPicture(Pic{Address: "http://localhost:8923/", Place: "/", W: 390, H: 844, Full: true, State: `after click on button "Delete"`, Act: `click on button "Delete"`})
	if got := s.ShotsMissing(); len(got) != 0 || len(s.ShotsUnreviewed()) != 2 {
		t.Fatalf("a state at each width: missing %q, unreviewed %q", got, s.ShotsUnreviewed())
	}
	// A state pictured with something over it, then again without: the
	// second is the one that needs its narrow picture.
	env, _ = pageWork(t, map[string]string{"index.html": "<!doctype html>\n<form><input name=\"title\">\n<button>Add</button></form>\n"})
	s = env.State
	add := Pic{Address: "http://localhost:8923/", Place: "/", W: 1280, H: 800, Full: true, State: `after click on button "Add"`, Act: `click on button "Add"`}
	covered := add
	covered.Covered, covered.NoProof = "div.toast (40% of the view)", "something covers the page"
	s.AddPicture(covered)
	again := s.AddPicture(add)
	if got := s.ShotsMissing(); !slices.Contains(got, fmt.Sprintf(`%s of index.html as it is in #%d (after click on button "Add")`, ShotNarrowName, again.N)) {
		t.Fatalf("the state pictured again, uncovered: %q", got)
	}
}

// A model that goes on twice from pictures without writing what it saw in
// them has its next picture, verify, task tick and job stop refused (an
// agent's stop, and every other call, run), with the pictures named, until
// its next text writes it; one review named by number counts for that
// picture. Another agent's calls run.
func TestReviewOwedHoldsCalls(t *testing.T) {
	withBrowser(t, true)
	env, _ := pageWork(t, map[string]string{"index.html": "<!doctype html><h1>Shop</h1>\n<p>Open daily.</p>\n"})
	s := env.State
	s.RecordChecks(true, "", "test passed")
	s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 1280, H: 800, Full: true})
	s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 390, H: 844, Full: true})
	if missed, _ := s.ReviewPictures("", "Desktop looks clean."); len(missed) != 2 || s.ReviewRefusal("", "take it") != "" {
		t.Fatalf("told once, nothing refused yet: %v", missed)
	}
	if missed, _ := s.ReviewPictures("", "Mobile stacks cleanly."); len(missed) != 0 {
		t.Fatalf("told once: %v", missed)
	}
	want := "Not run: you went on twice without writing what you saw in #1 / 1280×800 and #2 / 390×844. Write seen:, wrong: and missing: (none where none) for each in your next message, then call verify again."
	if got := ReviewFirst(env, "verify", map[string]any{"checks": []any{"true"}}); got != want {
		t.Fatalf("verify: %q", got)
	}
	env.BG = NewBackground()
	server := &bgItem{BackgroundItem: BackgroundItem{Kind: KindShell, Label: "php -S localhost:8000"}}
	env.BG.add(server)
	builder := env.BG.StartAgent("builder", "build it", func(ctx context.Context, _ Progress) (string, error) { <-ctx.Done(); return "", nil })
	t.Cleanup(env.BG.StopAll)
	for _, c := range []struct {
		name string
		args map[string]any
		then string // "" when it runs
	}{
		{"screenshot", map[string]any{"url": "http://localhost:8000/"}, "take it"},
		{"browser", map[string]any{"action": "screenshot", "full": true}, "take it"},
		{"browser", map[string]any{"action": "click", "ref": "e3"}, ""},
		{"jobs", map[string]any{"action": "stop", "id": float64(server.ID)}, "stop it"},
		{"jobs", map[string]any{"action": "stop", "id": float64(builder.ID)}, ""},
		{"jobs", map[string]any{"action": "output", "id": float64(server.ID)}, ""},
		{"edit", map[string]any{"file_path": "index.html"}, ""},
		{"run_shell_command", map[string]any{"command": "curl -s localhost:8000/"}, ""},
	} {
		got := ReviewFirst(env, c.name, c.args)
		if c.then == "" && got != "" || c.then != "" && !strings.HasSuffix(got, "then "+c.then+" again.") {
			t.Errorf("%s %v: %q", c.name, c.args, got)
		}
	}
	todo := TodoWrite{}.Run(context.Background(), env, map[string]any{"todos": []any{map[string]any{"content": "Write index.html", "status": "completed"}}})
	if !strings.Contains(todo.Content, `Not ticked: "Write index.html". You went on twice without writing what you saw in #1 / 1280×800 and #2 / 390×844: write seen:, wrong: and missing: (none where none) for each in your next message, and Kyro marks it completed.`) || strings.Contains(todo.Content, "run verify") {
		t.Fatalf("todo tick: %s", todo.Content)
	}
	if got := s.ReviewRefusal("builder#1", "take it"); got != "" {
		t.Fatalf("another agent's calls run: %s", got)
	}
	s.ReviewPictures("", "#1 desktop: seen: the name and hours; wrong: none; missing: none. Running verify now.")
	if got := s.ReviewRefusal("", "call verify"); !strings.Contains(got, "what you saw in #2 / 390×844. Write") {
		t.Fatalf("#1 reviewed by number, #2 still owed: %q", got)
	}
	s.ReviewPictures("", "#2 phone: seen: the name; wrong: none; missing: none")
	if got := s.ReviewRefusal("", "call verify"); got != "" || s.Unverified() {
		t.Fatalf("reviewed: %q, unverified %v", got, s.Unverified())
	}
}

// The review words only mentioned ("write seen:, wrong: and missing:"), or
// a seen: that says nothing, review nothing and name no fault. A reply's
// reasoning reviews as its words do, the one that reviews most counting,
// never both added up.
func TestReviewWordsMentionedAreNoReview(t *testing.T) {
	for text, want := range map[string]int{
		"Write seen:, wrong: and missing: (none where none) for each in your next message.":                                         0,
		"- admin.php (#8): seen: ... wrong: none. missing: none.":                                                                   0,
		"Kyro wants seen:, wrong: and missing: for each.\n#1 seen: the name. wrong: none. missing: none.":                           1,
		"**Seen:** the hero\n**Wrong:** none\n**Missing:** none":                                                                    1,
		"#1 seen: the hero; wrong: none; missing: none\n#2 seen: the form, wrong: - , missing: nothing":                             2,
		"Write seen:, wrong: and missing: for the pictures #1 and #2, then mark it completed. #1 seen: x wrong: none missing: none": 1,
	} {
		if got := reviews(text); got != want || faultNamed(text) {
			t.Errorf("%q: %d reviews (want %d), fault %v", text, got, want, faultNamed(text))
		}
	}
	withBrowser(t, true)
	env, _ := pageWork(t, map[string]string{"index.html": "<!doctype html><h1>Shop</h1>\n<p>Open daily.</p>\n"})
	s := env.State
	s.RecordChecks(true, "", "test passed")
	s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 1280, H: 800, Full: true})
	s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 390, H: 844, Full: true})
	one := "#1 seen: the name and hours; wrong: none; missing: none"
	if missed, _ := s.ReviewPictures("", one, one); len(missed) != 1 || missed[0].N != 2 {
		t.Fatalf("one review in the words and the same in the reasoning reviews #1 alone: %v", missed)
	}
	if missed, _ := s.ReviewPictures("", "Mobile stacks cleanly.", "#2 seen: the name, stacked. wrong: none. missing: none."); len(missed) != 0 || s.Unverified() {
		t.Fatalf("reviewed while it thought: %v, unverified %v", missed, s.Unverified())
	}
}

// A picture at a phone's width says what Kyro measured of the page that
// may not fit it, for the review to judge.
func TestMeasuredAtPhoneWidth(t *testing.T) {
	withBrowser(t, true)
	env, _ := pageWork(t, map[string]string{"index.html": "<!doctype html><h1>Shop</h1>\n<p>Open daily.</p>\n"})
	p, look := addPicture(env, Pic{Address: "http://localhost:8000/", Place: "/", W: 390, H: 844, Full: true,
		Layout: []string{`h1 "Harbour Beans" is 177 px wide, beside a block 87 px wide`}}, nil)
	if !strings.HasSuffix(look, ` Kyro measured at 390 px: h1 "Harbour Beans" is 177 px wide, beside a block 87 px wide. Name under wrong: each that is a fault, and under seen: each that is meant.`) || p.Reviewed {
		t.Fatalf("measured: %s", look)
	}
	if _, look := addPicture(env, Pic{Address: "http://localhost:8000/", Place: "/", W: 1280, H: 800, Full: true}, nil); strings.Contains(look, "measured") {
		t.Fatalf("nothing measured: %s", look)
	}
}

// squeezedPage is a hero that keeps its picture beside its text at a
// phone's width, unless stacked; a short footer row and a price row sit
// side by side on one line, as they may.
func squeezedPage(stacked bool) string {
	stack := ""
	if stacked {
		stack = "@media (max-width: 480px) { .hero { flex-direction: column } }"
	}
	return `<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1">
<style>body{margin:0;font:16px sans-serif} .hero{display:flex;gap:16px;padding:20px} .cup{width:160px;height:120px;flex:none;background:#c98a4b}
.text{flex:1} h1{font-size:34px;margin:0} .row{display:flex;justify-content:space-between;padding:0 20px} ` + stack + `</style>
<div class="hero"><div class="text"><h1>Harbour Beans</h1><p>Freshly roasted by the harbour, brewed to slow you down.</p></div><div class="cup"></div></div>
<div class="row"><h3>Espresso</h3><span>$3.50</span></div>
<footer class="row"><p>© 2026 Harbour Beans</p><p>Made by the water</p></footer>`
}

// A picture at a phone's width says what Kyro measured of the page that
// does not fit it: a row of text squeezed beside a block, and a page wider
// than the view; a page that stacks, and short rows on one line, say
// nothing.
func TestPhonePictureMeasuresTheLayout(t *testing.T) {
	if FindBrowser() == "" {
		t.Skip("no browser installed")
	}
	env := newEnv(t)
	env.State.MarkChanged(filepath.Join(env.Root, "style.css"))
	shoot := func(page string, w int) string {
		t.Helper()
		r := run(t, env, Screenshot{}, map[string]any{"url": serve(t, "", page), "width": w, "height": 844})
		if r.IsError {
			t.Fatalf("%+v", r)
		}
		return r.Content
	}
	got := shoot(squeezedPage(false), 390)
	if !strings.Contains(got, ` Kyro measured at 390 px: h1 "Harbour Beans" is `) || !strings.Contains(got, `; p "Freshly roasted by the harbour`) ||
		!strings.Contains(got, "beside a block 160 px wide") || strings.Contains(got, "Espresso") || strings.Contains(got, "2026") {
		t.Fatalf("a hero that did not stack: %s", got)
	}
	if got := shoot(squeezedPage(true), 390); strings.Contains(got, "measured") {
		t.Fatalf("a hero that stacks: %s", got)
	}
	if got := shoot(squeezedPage(false), 1280); strings.Contains(got, "measured") {
		t.Fatalf("wide, nothing is measured: %s", got)
	}
	wide := squeezedPage(true) + `<div style="width:600px;height:10px"></div>`
	if got := shoot(wide, 390); !strings.Contains(got, "Kyro measured at 390 px: the page is 600 px wide, so it scrolls sideways by 210 px. Name under wrong:") {
		t.Fatalf("a page wider than the phone: %s", got)
	}
}

// A browser picture after a click on a button is of the page in the state
// the click brought it to, and sizing the page for a phone keeps it: the
// picture at the other width shows the same state.
func TestBrowserPictureKeepsItsState(t *testing.T) {
	u := newBrowserUser(t, nil)
	s := formServer(t)
	u.do("open", list("url", s.URL+"/form"))
	u.do("type", list("ref", u.ref(`field "Name"`), "text", "Ann"))
	u.do("click", list("ref", u.ref(`button "Save"`)), "Saved Ann")
	u.do("screenshot", list("full", true))
	u.do("viewport", list("mobile", true))
	u.do("screenshot", list("full", true))
	u.do("click", list("ref", u.ref(`link "About us"`)))
	u.do("screenshot", list("full", true))
	pics := u.env.State.Pictures(time.Time{})
	if len(pics) != 3 || pics[0].Act != `click on button "Save"` || pics[1].State != pics[0].State || pics[1].Act != pics[0].Act || pics[1].W != 390 || pics[2].Act != "" {
		t.Fatalf("the pictures' states: %+v", pics)
	}
}
