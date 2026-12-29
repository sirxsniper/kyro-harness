package tools

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// reviewed is a review of one picture, as the model writes it.
const reviewed = "seen: the page\nwrong: none\nmissing: none"

// seen records an honest picture w pixels wide that the model took itself
// (of no page Kyro knows: it does for any), and the model's review of it;
// it reports whether that proved the work.
func seen(s *State, place string, w int) bool {
	was := s.Unverified()
	s.AddPicture(Pic{Place: place, W: w, H: 800, Own: true})
	s.ReviewPictures("", reviewed)
	return was && !s.Unverified()
}

// A picture of a changed page counts only once the model wrote, for each
// page and width, what it saw: seen, wrong and missing. A line that calls
// it clean is no review; the model is told once that it went on without
// one, and the pictures need no taking again.
func TestPicturesCountOnceReviewed(t *testing.T) {
	withBrowser(t, true)
	s := NewState()
	s.MarkChanged("/p/web/style.css")
	s.RecordChecks(true, "", "test passed")
	wide := s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 1280, H: 800, Full: true})
	narrow := s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 390, H: 844, Full: true})
	if !s.Unverified() || len(s.ShotsMissing()) != 0 || len(s.ShotsUnreviewed()) != 2 || !s.ShotDue() {
		t.Fatalf("taken and not reviewed: missing %v, unreviewed %v", s.ShotsMissing(), s.ShotsUnreviewed())
	}
	if g := shotGate(s); g != "the checks passed and the changed screen is pictured. Still to write in your next message: seen:, wrong: and missing: for each of #1 and #2, then advance" {
		t.Fatalf("a workflow's gate: %s", g)
	}
	missed, _ := s.ReviewPictures("", "Desktop and phone both look clean.")
	if len(missed) != 2 || missed[0].N != wide.N || missed[1].N != narrow.N || !s.Unverified() {
		t.Fatalf("a one-line verdict is no review: %v", missed)
	}
	if again, _ := s.ReviewPictures("", "Both still clean."); len(again) != 0 {
		t.Fatalf("told once: %v", again)
	}
	if s.ReviewPictures("", "1280: seen: the hero; wrong: none; missing: none"); !s.Unverified() {
		t.Fatal("one page and width reviewed of two")
	}
	s.ReviewPictures("", "**Seen:** the hero, the form\n**Wrong:** none\n**Missing:** none\n\n390:\n- Seen: the form stacks\n- Wrong: none\n- Missing: nothing")
	if s.Unverified() || s.ShotDue() || len(s.ShotsUnreviewed()) != 0 {
		t.Fatal("the review of both completes the proof")
	}
	if !strings.Contains(strings.Join(s.Evidence, " | "), "#1 / 1280×800, full page, as loaded") {
		t.Fatalf("evidence: %q", s.Evidence)
	}
}

// A review that names something wrong or missing proves nothing: its
// pictures are no proof, and are to take again after the fix. One that
// says none (nothing, n/a, a dash, no …) is clean.
func TestReviewThatNamesAFaultIsNoProof(t *testing.T) {
	withBrowser(t, true)
	s := NewState()
	s.MarkChanged("/p/web/style.css")
	s.RecordChecks(true, "", "test passed")
	s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 1280, H: 800, Full: true})
	s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 390, H: 844, Full: true})
	missed, faulted := s.ReviewPictures("", "1280: seen: the form; wrong: none; missing: none\n390:\n- Seen: the form stacks\n- Wrong: a 56 px gap above the button\n- Missing: none")
	if len(missed) != 0 || len(faulted) != 2 || !s.Unverified() || len(s.ShotsMissing()) != 2 || faulted[0].NoProof != "its review names something wrong or missing" {
		t.Fatalf("a fault named: missed %v, faulted %v, missing %v", missed, faulted, s.ShotsMissing())
	}
	for text, want := range map[string]bool{
		"seen: the hero\nwrong: none\nmissing: none":                    false,
		"**Seen:** the hero **Wrong:** Nothing. **Missing:** n/a":       false,
		"seen: x; wrong: -; missing: (none)":                            false,
		"seen: x\nwrong: no overflow or gaps\nmissing: none found":      false,
		"seen: x\nwrong:\n- none\nmissing:\n- none":                     false,
		"seen: x\nwrong: — none\nmissing: all good":                     false,
		"seen: x; wrong: the button overlaps the footer; missing: none": true,
		"seen: x\nwrong: none\nmissing: the opening hours":              true,
		"seen: x\nwrong:\n- the logo is blurry\nmissing: none":          true,
		"seen: x; missing: none, wrong: the price is cut off":           true,
		// Kyro's measure answered: what is meant is no fault.
		"seen: x; wrong: not a fault: the two-column grid is meant; missing: none": false,
		"seen: x; wrong: no fault, the row is meant; missing: none":                false,
	} {
		if got := faultNamed(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

// The review a reply's words write is the review: its reasoning thinking
// aloud about a fault it then dismisses (wrong: ... not wrong; wait, a
// hidden wrong:?) names none.
func TestReasoningThinkingAloudNamesNoFault(t *testing.T) {
	withBrowser(t, true)
	words := "#1 seen: the table, five columns; wrong: none; missing: none.\n#2 seen: the table scrolls inside its card; wrong: none; missing: none."
	for _, reasoning := range []string{
		`#2 seen: all 5 columns now visible. wrong: "Alex Ray" wraps to two lines - acceptable, not wrong. missing none.`,
		`In our previous analysis wrong: none for all. Wait maybe there is a hidden wrong: check screenshots again carefully`,
	} {
		s := NewState()
		s.MarkChanged("/p/web/style.css")
		s.RecordChecks(true, "", "test passed")
		s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 1280, H: 800, Full: true})
		s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 390, H: 844, Full: true})
		if missed, faulted := s.ReviewPictures("", words, reasoning); len(missed)+len(faulted) != 0 || len(s.ShotsUnreviewed()) != 0 {
			t.Errorf("%q: missed %v, faulted %v", reasoning, missed, faulted)
		}
	}
}

// A review whose seen has a dash for its colon ("seen — the form") is a
// review all the same: models write it so beside the calls they go on to.
func TestReviewWithSeenDash(t *testing.T) {
	withBrowser(t, true)
	for _, text := range []string{
		"Screenshot #1 (index, desktop): seen — the form and the slots. wrong: none. missing: none.",
		"**Seen** – the form\n**Wrong:** none\n**Missing:** none",
		"seen - the form; wrong: none; missing: none",
	} {
		s := NewState()
		s.MarkChanged("/p/web/style.css")
		s.RecordChecks(true, "", "test passed")
		s.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 1280, H: 800, Full: true})
		if missed, faulted := s.ReviewPictures("", text); len(missed)+len(faulted) != 0 || len(s.ShotsUnreviewed()) != 0 {
			t.Fatalf("%q: missed %v, faulted %v", text, missed, faulted)
		}
	}
}

// Another agent's review, or one written before the picture was taken,
// reviews nothing; a picture taken when no changed screen needs one is
// never asked about, and one an agent left unreviewed is no proof once it
// has ended.
func TestReviewIsOfTheAgentsOwnPictures(t *testing.T) {
	withBrowser(t, true)
	s := NewState()
	s.AddPicture(Pic{Place: "/", W: 1280, H: 800, Full: true, Own: true})
	if got := s.Pictures(s.lastChange); len(got) != 1 || !got[0].Reviewed {
		t.Fatalf("nothing changed: no review asked: %+v", got)
	}
	s.MarkChanged("/p/web/style.css")
	s.ReviewPictures("builder#1", reviewed+"\n"+reviewed)
	s.AddPicture(Pic{Place: "/", W: 1280, H: 800, Own: true, Owner: "builder#1"})
	s.AddPicture(Pic{Place: "/", W: 390, H: 800, Own: true, Owner: "builder#1"})
	if s.ReviewPictures("", reviewed+"\n"+reviewed); len(s.ShotsUnreviewed()) != 2 {
		t.Fatal("the main agent's words review only its own pictures")
	}
	s.LeavePictures("builder#1")
	if !slices.Equal(s.ShotsMissing(), []string{ShotWideName, ShotNarrowName}) || len(s.ShotsUnreviewed()) != 0 {
		t.Fatalf("an ended builder's unreviewed pictures are to take again: %v", s.ShotsMissing())
	}
}

// What is still to take is said once, after all the pictures of a reply's
// calls: a wide and a narrow one taken together leave nothing to take.
func TestStandingAfterTheBatch(t *testing.T) {
	withBrowser(t, true)
	s := NewState()
	s.MarkChanged("/p/web/style.css")
	before := s.now()
	if got := s.PictureStanding("", before); got != "" {
		t.Fatalf("no picture taken: %q", got)
	}
	s.AddPicture(Pic{Place: "/", W: 1280, H: 800, Full: true, Own: true})
	if got := s.PictureStanding("", before); !strings.Contains(got, "Still to take after your last change: "+ShotNarrowName) {
		t.Fatalf("the wide one alone: %q", got)
	}
	s.AddPicture(Pic{Place: "/", W: 390, H: 844, Full: true, Own: true})
	got := s.PictureStanding("", before)
	if strings.Contains(got, "Still to take") || !strings.Contains(got, "every picture needed") || !strings.Contains(got, "#1 and #2") {
		t.Fatalf("both, taken together: %q", got)
	}
}

// A page of its own (an index page, a page another changed page sends its
// form or links to, a page pictured already) needs a wide and a narrow
// picture of all of itself; a style sheet those of the pages, or of any
// page where no page changed; a part of a page (a template, an include)
// none of its own.
func TestPicturesOfEachChangedPage(t *testing.T) {
	withBrowser(t, true)
	root := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
		return p
	}
	index := write("index.php", `<?php include 'header.php'; ?><form action="book.php" method="post"><button>Book</button></form><a href="/admin.php?x=1">Admin</a>`)
	book := write("book.php", `<?php include 'header.php'; ?><main><p>Booked</p></main>`)
	admin := write("admin.php", `<table><tr><td>Time</td></tr></table>`)
	header := write("header.php", `<!doctype html><html><head><link rel="stylesheet" href="style.css"></head>`)
	part := write("views/card.php", `<div class="card"></div>`)
	css := write("style.css", "body{margin:0}\n")
	env := &Env{Root: root, State: NewState()}
	s := env.State
	for _, p := range []string{index, book, admin, header, part, css} {
		markFile(env, p, nil, fileHead(p), true)
	}
	of := func(page string) []string {
		return []string{ShotWideName + " of " + page, ShotNarrowName + " of " + page}
	}
	want := slices.Concat(of("admin.php"), of("book.php"), of("index.php")) // the style sheet's are theirs
	if got := s.ShotsMissing(); !slices.Equal(got, want) {
		t.Fatalf("missing:\n%q\nwant\n%q", got, want)
	}
	shoot := func(address string, w int, more Pic) {
		more.Address, more.Place, more.W, more.H = address, pagePlace(root, address), w, 800
		s.AddPicture(more)
		s.ReviewPictures("", reviewed)
	}
	shoot("http://localhost:8000/", 1280, Pic{Full: true})
	shoot("http://localhost:8000/index.php", 390, Pic{Full: true})
	shoot("http://localhost:8000/book.php", 1280, Pic{Full: true, State: `after click on button "Book"`})
	shoot("http://localhost:8000/book.php", 390, Pic{PageH: 2000}) // only the top of it
	shoot("http://localhost:8000/admin.php?x=1", 390, Pic{Full: true, Covered: "nav#menu (58% of the view)"})
	want = slices.Concat(of("admin.php"), []string{ShotNarrowName + " of book.php"})
	if got := s.ShotsMissing(); !slices.Equal(got, want) {
		t.Fatalf("after the pictures:\n%q\nwant\n%q", got, want)
	}
	shoot("http://localhost:8000/book.php", 390, Pic{Full: true})
	shoot("http://localhost:8000/admin.php", 1280, Pic{Full: true})
	shoot("http://localhost:8000/admin", 390, Pic{Full: true})
	if got := s.ShotsMissing(); len(got) != 0 {
		t.Fatalf("every page pictured: %q", got)
	}
}

// A page's address is that of its file: a file address of it, or a web
// address whose path ends as the file's does.
func TestShowsFile(t *testing.T) {
	root := t.TempDir()
	at := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	for _, c := range []struct {
		address, file string
		want          bool
	}{
		{"http://localhost:8000/", "index.php", true},
		{"http://127.0.0.1:8000/index.html", "index.html", true},
		{"http://localhost:8000/?page=2", "public/index.php", true},
		{"http://localhost:8000/admin.php?x=1#top", "admin.php", true},
		{"http://localhost:8000/admin", "admin.php", true},
		{"http://localhost:8000/admin", "admin/index.html", true},
		{"http://localhost:8000/admin/", "admin/index.html", true},
		{"http://localhost:8000/admin/", "admin.php", false},
		{"http://localhost:8000/book.php", "admin.php", false},
		{"http://localhost:8000/sub/page.html", "page.html", false},
		{"http://localhost:8000/", "about.html", false},
		{fileAddress(at("web/index.html")), "web/index.html", true},
		{fileAddress(at("web/index.html")), "index.html", false},
		{"", "index.html", false},
	} {
		if got := showsFile(c.address, at(c.file)); got != c.want {
			t.Errorf("%s shows %s: %v, want %v", c.address, c.file, got, c.want)
		}
	}
}

// A picture says what it is of: the page, its size, all of it or its top,
// after what, and what covers it.
func TestPictureLine(t *testing.T) {
	for _, c := range []struct {
		p    Pic
		want string
	}{
		{Pic{N: 3, Place: "/index.php", W: 1280, H: 800, Full: true}, "#3 /index.php 1280×800, full page, as loaded"},
		{Pic{N: 4, Place: "/", W: 390, H: 844, PageH: 2400, State: `after click on button "Send"`}, `#4 / 390×844, top 844 of 2400 px, after click on button "Send"`},
		{Pic{N: 5, Place: "/", W: 390, H: 844, Full: true, Covered: "nav#menu (58% of the view)"}, "#5 / 390×844, full page, as loaded, covered by nav#menu (58% of the view)"},
		{Pic{N: 6, Place: "index.html", W: 1280, H: 800}, "#6 index.html 1280×800, top of the page, as loaded"},
		{Pic{N: 7, Place: `window "Snake"`, W: 800, H: 600, Window: true}, `#7 window "Snake" 800×600`},
		{Pic{N: 8, Place: "/", W: 390, H: 844, Full: true, PageH: 6006}, "#8 / 390×844, full page (its top 5000 of 6006 px), as loaded"},
	} {
		if got := c.p.Line(); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// A picture of all of a page longer than a picture holds (its top
// fullMost pixels) is all a picture can show of it: it counts as the whole
// page, and says how much of it it holds.
func TestLongPagePicturedWholeIsProof(t *testing.T) {
	withBrowser(t, true)
	root := t.TempDir()
	index := filepath.Join(root, "index.html")
	os.WriteFile(index, []byte("<!doctype html><section></section>"), 0o644)
	env := &Env{Root: root, State: NewState()}
	s := env.State
	markFile(env, index, nil, fileHead(index), true)
	s.RecordChecks(true, "", "test passed")
	long := pageAnswer{Height: 6006, View: 800}
	for _, w := range []int{1280, 390} {
		p := long.picture(Pic{Address: fileAddress(index), Place: "index.html", W: w, H: 800}, true)
		p, look := addPicture(env, p, nil)
		if !p.Full || p.NoProof != "" || !strings.Contains(look, "write for it seen:") || !strings.Contains(p.sizeWords(), "the whole page 6006 px high, of which the picture holds the top 5000") {
			t.Fatalf("all of a long page: %+v: %s (%s)", p, look, p.sizeWords())
		}
	}
	if s.ReviewPictures("", reviewed+"\n"+reviewed); s.Unverified() || s.ShotsOwed() {
		t.Fatalf("pictured whole at both widths and reviewed: %s", s.PicturesOwed())
	}
}

// Pictures the model took itself are of no page Kyro knows: they prove the
// one page that needs pictures, never each of several, which only pictures
// of each at its own address do.
func TestOwnPicturesProveOnlyTheOnePage(t *testing.T) {
	withBrowser(t, true)
	root := t.TempDir()
	page := func(name, body string) string {
		p := filepath.Join(root, name)
		os.WriteFile(p, []byte(body), 0o644)
		return p
	}
	index := page("index.html", `<!doctype html><a href="admin.html">Admin</a>`)
	admin := page("admin.html", `<!doctype html><table></table>`)
	env := &Env{Root: root, State: NewState()}
	s := env.State
	markFile(env, index, nil, fileHead(index), true)
	s.RecordChecks(true, "", "test passed")
	seen(s, "shots/wide.png", 1280)
	if !seen(s, "shots/phone.png", 390) {
		t.Fatalf("the one page, pictured by the model: %v", s.ShotsMissing())
	}
	markFile(env, index, fileHead(index), []byte(`<!doctype html><a href="admin.html">Admin</a><p>New</p>`), false)
	markFile(env, admin, nil, fileHead(admin), true)
	s.RecordChecks(true, "", "test passed")
	seen(s, "shots/wide.png", 1280)
	if seen(s, "shots/phone.png", 390) || len(s.ShotsMissing()) != 4 {
		t.Fatalf("two pages are not proven by two pictures of neither: %v", s.ShotsMissing())
	}
}

// kd-014: the owner's model read its own full-page pictures, 1280×16876 and
// 780×52764, which it is shown shrunk to 152×2000 and 30×2000; both
// counted as the wide and the narrow picture, and its reply described
// details it could not have seen. A picture of more of the page than a
// full-page picture holds is no proof; one within it still counts.
func TestOwnPictureTooTallToSeeIsNoProof(t *testing.T) {
	withBrowser(t, true)
	root := t.TempDir()
	index := filepath.Join(root, "index.html")
	os.WriteFile(index, []byte(`<!doctype html><p>Hi</p>`), 0o644)
	env := &Env{Root: root, State: NewState()}
	markFile(env, index, nil, fileHead(index), true)
	env.State.RecordChecks(true, "", "test passed")
	shot := func(name string, w, h int) string {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				img.Set(x, y, color.RGBA{uint8(y * 255 / h), uint8(x * 255 / w), 90, 255})
			}
		}
		p := filepath.Join(root, "shots", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		var buf bytes.Buffer
		png.Encode(&buf, img)
		os.WriteFile(p, buf.Bytes(), 0o644)
		fi, _ := os.Stat(p)
		return ownShot(env, p, fi, buf.Bytes())
	}
	for _, c := range []struct {
		name string
		w, h int
		want string
	}{
		{"desktop-full.png", 1280, 16876, "it holds 16876 px of the page, so it is shown to you shrunk to 151×2000, too small to see the page"},
		{"mobile-full.png", 780, 12000, "it holds 6000 px of the page, so it is shown to you shrunk to 130×2000, too small to see the page"},
		// a 3x phone's past what Kyro's own full-page picture shows of each pixel
		{"mobile3x-full.png", 1170, 15600, "it holds 5200 px of the page, so it is shown to you shrunk to 150×2000, too small to see the page"},
		// a wide one is shown shrunk by its width the same way (kd-014 review: it counted)
		{"desktop-wide.png", 12000, 3000, "it holds a page 12000 px wide, so it is shown to you shrunk to 2000×500, too small to see the page"},
	} {
		if got := shot(c.name, c.w, c.h); !strings.Contains(got, "does not count as proof: "+c.want) {
			t.Errorf("%s: %s", c.name, got)
		}
	}
	if !env.State.Unverified() || len(env.State.ShotsMissing()) != 2 {
		t.Fatalf("pictures too small to see proved the page: %v", env.State.ShotsMissing())
	}
	for _, c := range []struct {
		name string
		w, h int
	}{
		{"desktop.png", 1280, 4800},
		// shown at 173×2000: each of the page's pixels at more than Kyro's own 390×5000 (156×2000) shows it
		{"mobile.png", 780, 9000},
		{"mobile3x.png", 1170, 15000}, // at Kyro's own: 156×2000
		{"desktop-side.png", 5000, 1200},
	} {
		if got := shot(c.name, c.w, c.h); !strings.Contains(got, "It counts as screenshot #") {
			t.Errorf("%s: %s", c.name, got)
		}
	}
	if missing := env.State.ShotsMissing(); len(missing) != 0 {
		t.Fatalf("the pictures within a full page's height: %v", missing)
	}
}
