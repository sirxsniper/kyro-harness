package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// edited is a tool line for a change to path with the given diff rows.
func edited(path string, rows ...string) agent.Event {
	return agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: path, Display: path + "  +1 -1", Diff: strings.Join(rows, "\n")}
}

// on is a code colour drawn on a fill.
func on(k hlKind, bg lipgloss.TerminalColor) string { return sgrOf(hlStyle(k).Background(bg)) }

// lit are the parts of line i's text that paintDiff marks as changed.
func lit(lines []string, lang string, i int) []string {
	_, text := diffKind(lines[i])
	var out []string
	for _, r := range paintDiff(lines, lang)[i].hot {
		out = append(out, text[r[0]:r[1]])
	}
	return out
}

// Removed, added and kept rows of a change keep their code's colours on
// their fills; the numbers and signs stay as they were.
func TestDiffRowsKeepTheirCodeColours(t *testing.T) {
	inColour(t)
	out := renderToolEnd(edited("run.go", " 10 func run() error {", "-11     return nil", "+11     return errors.New(\"no\")", " 12 }"), 100, false)
	rows := strings.Split(out, "\n")
	if len(rows) < 5 {
		t.Fatalf("rows: %q", ansi.Strip(out))
	}
	if !strings.Contains(rows[1], sgrOf(hlStyle(hlKeyword))+"func") || strings.Contains(rows[1], "48;") {
		t.Fatalf("a kept row is coloured, with no fill: %q", rows[1])
	}
	if !strings.Contains(rows[2], on(hlKeyword, cDelBG)+"return") || !strings.Contains(rows[2], on(hlKeyword, cDelBG)+"nil") {
		t.Fatalf("a removed row's code on the red fill: %q", rows[2])
	}
	if !strings.Contains(rows[3], on(hlString, cAddBG)+`"no"`) || !strings.Contains(rows[3], on(hlPlain, cAddBG)+" errors.New(") {
		t.Fatalf("an added row's code on the green fill: %q", rows[3])
	}
	if !strings.Contains(rows[2], sgrOf(lipgloss.NewStyle().Background(cDelBG).Foreground(cBad))+"  11 − ") ||
		!strings.Contains(rows[3], sgrOf(lipgloss.NewStyle().Background(cAddBG).Foreground(cOK))+"  11 + ") ||
		!strings.Contains(rows[1], sgrOf(sDim)+"  10   ") {
		t.Fatalf("the numbers and signs change: %q", out)
	}
	for _, r := range rows[1:4] {
		if w := lipgloss.Width(r); r != rows[1] && w != 98 {
			t.Fatalf("a band is %d wide: %q", w, ansi.Strip(r))
		}
	}
	// A language with no colours, and prose, are drawn as before.
	out = renderToolEnd(edited("app.cfg", "-3 port = 80", "+3 port = 8080"), 100, false)
	if !strings.Contains(out, sgrOf(lipgloss.NewStyle().Background(cDelBG).Foreground(cText))+"port = ") {
		t.Fatalf("plain text on its band: %q", out)
	}
}

// What one row leaves open (a block comment) colours the rows after it,
// the file as it was and as it is now each going on from its own rows; a
// gap between parts starts both again.
func TestHighlightCarriesAcrossRowsAsTwoStreams(t *testing.T) {
	inColour(t)
	out := renderToolEnd(edited("run.go",
		" 4 /* The session",
		"-5 lasts a day */ old := 1",
		"+5 is one hour long and ends at midnight */ fresh := 2",
		" 6 return"), 110, false)
	rows := strings.Split(out, "\n")
	if !strings.Contains(rows[2], on(hlComment, cDelBG)+"lasts a day */") || !strings.Contains(rows[2], on(hlPlain, cDelBG)+" old := ") {
		t.Fatalf("the removed row goes on with the comment: %q", rows[2])
	}
	if !strings.Contains(rows[3], on(hlComment, cAddBG)+"is one hour long and ends at midnight */") || !strings.Contains(rows[3], on(hlPlain, cAddBG)+" fresh := ") {
		t.Fatalf("the added row goes on with the comment: %q", rows[3])
	}
	if !strings.Contains(rows[4], sgrOf(hlStyle(hlKeyword))+"return") {
		t.Fatalf("the comment closed on both sides: %q", rows[4])
	}

	// A comment opened on a removed row is not open on the added rows.
	out = renderToolEnd(edited("run.go", " 1 x := 1", "-2 /* the old way", "+2 y := 2", "+3 z := 3", " 3 w := 4"), 100, false)
	rows = strings.Split(out, "\n")
	if !strings.Contains(rows[2], on(hlComment, cDelBG)+"/* the old way") {
		t.Fatalf("the removed row opens a comment: %q", rows[2])
	}
	if strings.Contains(rows[3], on(hlComment, cAddBG)) || strings.Contains(rows[4], on(hlComment, cAddBG)) || strings.Contains(rows[5], sgrOf(hlStyle(hlComment))) {
		t.Fatalf("a row of the file as it is now is a comment: %q", rows[3:6])
	}
	if !strings.Contains(rows[3], on(hlPlain, cAddBG)+"y := ") || !strings.Contains(rows[5], sgrOf(hlStyle(hlPlain))+"w := ") {
		t.Fatalf("the new file's rows are code: %q", rows[3:6])
	}

	// A gap between parts starts afresh.
	out = renderToolEnd(edited("run.go", "-2 /* the old way", " … ", "-9 x := 1", "+9 x := 2"), 100, false)
	if rows = strings.Split(out, "\n"); !strings.Contains(rows[3], on(hlPlain, cDelBG)+"x := ") {
		t.Fatalf("after a gap the row is code: %q", rows[3])
	}
}

// Inside a changed line, the words that changed from the line it became
// are lit; rows with no partner, and a line rewritten almost whole, are
// not.
func TestChangedWordsAreLitInPairedLines(t *testing.T) {
	lines := []string{
		" 23     }",
		"-24     expires := time.Now().Unix() + 3600*1000",
		"-25     log.Printf(\"login %s until %d\", user, expires)",
		"-26     total := price * qty",
		"+24     // The session lasts one hour.",
		"+25     expires := time.Now().Add(time.Hour)",
		"+26     log.Printf(\"login %s until %s\", user, expires.Format(time.RFC3339))",
		"+27     fmt.Println(\"checkout\", basket)",
		" 28     fmt.Fprintln(w, \"welcome\", user)",
	}
	want := map[int][]string{
		1: {"Unix() + 3600*1000"},
		2: {"%d"},
		5: {"Add(time.Hour)"},
		6: {"%s", ".Format(time.RFC3339)"},
	}
	for i := range lines {
		if got := lit(lines, "go", i); fmt.Sprint(got) != fmt.Sprint(want[i]) {
			t.Errorf("row %d %q: lit %q, want %q", i, lines[i], got, want[i])
		}
	}
	// Lines with no partner: added only, removed only.
	if got := lit([]string{" 1 a", "+2 b := 1", "+3 c := 2"}, "go", 1); got != nil {
		t.Fatalf("an added line: %q", got)
	}
	if got := lit([]string{"-2 b := 1", " 3 c := 2"}, "go", 0); got != nil {
		t.Fatalf("a removed line: %q", got)
	}
	// The same in a file with no colours: the words are still lit.
	if got := lit([]string{"-3 port = 80", "+3 port = 8080"}, "", 1); fmt.Sprint(got) != "[8080]" {
		t.Fatalf("plain text: %q", got)
	}

	inColour(t)
	out := renderToolEnd(edited("server.go", lines...), 120, false)
	rows := strings.Split(out, "\n")
	if !strings.Contains(rows[2], on(hlPlain, cDelWordBG)+"Unix() + ") || !strings.Contains(rows[2], on(hlNumber, cDelWordBG)+"3600") ||
		!strings.Contains(rows[2], on(hlPlain, cDelBG)+"    expires := time.Now().") {
		t.Fatalf("the changed words on the stronger red: %q", rows[2])
	}
	if !strings.Contains(rows[6], on(hlPlain, cAddWordBG)+"Add(time.Hour)") || !strings.Contains(rows[6], on(hlPlain, cAddBG)+"    expires := time.Now().") {
		t.Fatalf("the changed words on the stronger green: %q", rows[6])
	}
	for _, i := range []int{4, 5, 8} {
		if strings.Contains(rows[i], bgOf(cAddWordBG)) || strings.Contains(rows[i], bgOf(cDelWordBG)) {
			t.Fatalf("row %d is lit: %q", i, rows[i])
		}
	}
}

// bgOf is the code that sets c as the background.
func bgOf(c lipgloss.TerminalColor) string {
	s := sgrOf(lipgloss.NewStyle().Background(c))
	return strings.TrimSuffix(strings.TrimPrefix(s, "\x1b["), "m")
}

// The lit words stay lit on every row of a line drawn over several: a
// prose line on its two rows, a code line on its ↳ rows in ctrl+o, and on
// a row cut to the window, up to the cut.
func TestLitWordsSurviveWrapping(t *testing.T) {
	inColour(t)
	was := "-13 - Storage: a note gets a list of tags, kept in the order they were added, and a tag given twice is stored once."
	now := "+13 - Storage: a note gets a list of tags, kept in the order they were added, and a tag given twice is kept once."
	look := diffLookFor("plan.md", []string{was, now})
	body := func(bg lipgloss.TerminalColor) lipgloss.Style {
		return lipgloss.NewStyle().Background(bg).Foreground(cText)
	}
	for i, c := range []struct {
		hot  lipgloss.TerminalColor
		word string
	}{{cDelWordBG, "stored"}, {cAddWordBG, "kept"}} {
		rows := strings.Split(look.row(i, 80), "\n")
		if len(rows) != 2 {
			t.Fatalf("a long prose line takes two rows: %q", rows)
		}
		if strings.Contains(rows[0], bgOf(c.hot)) || !strings.Contains(rows[1], sgrOf(body(c.hot))+c.word) {
			t.Fatalf("the changed word is lit on the second row:\n%q\n%q", rows[0], rows[1])
		}
		for _, r := range rows {
			if w := lipgloss.Width(r); w != 78 {
				t.Fatalf("a row is %d wide: %q", w, ansi.Strip(r))
			}
		}
	}

	// ctrl+o: a long line goes on to ↳ rows, each piece with its colours
	// and the changed word where it falls.
	long := strings.Repeat("x", 70)
	e := edited("run.go", "-5 call(\""+long+"\", first, oldName)", "+5 call(\""+long+"\", first, newName)")
	rows := outputRows(&e, 60)
	if len(rows) != 6 || !strings.Contains(ansi.Strip(rows[1]), "↳ ") || !strings.Contains(ansi.Strip(rows[2]), "↳ oldName)") {
		t.Fatalf("two lines over three rows each: %q", rows)
	}
	if !strings.Contains(rows[2], on(hlPlain, cDelWordBG)+"oldName") || !strings.Contains(rows[5], on(hlPlain, cAddWordBG)+"newName") {
		t.Fatalf("the changed words on the ↳ rows:\n%q\n%q", rows[2], rows[5])
	}
	if !strings.Contains(rows[0], on(hlString, cDelBG)+"\"xxx") || !strings.Contains(rows[1], on(hlString, cDelBG)+"xxx") {
		t.Fatalf("the string's colour on both rows:\n%q\n%q", rows[0], rows[1])
	}
	for _, r := range rows {
		if w := lipgloss.Width(r); w != 58 {
			t.Fatalf("a row is %d wide: %q", w, ansi.Strip(r))
		}
	}

	// A row cut to the window keeps the words lit up to the cut, and its
	// band its width.
	e = edited("run.go", "-5 x := oldValue + "+long, "+5 x := newValue + "+long)
	rows = strings.Split(renderToolEnd(e, 60, false), "\n")
	if !strings.Contains(rows[1], on(hlPlain, cDelWordBG)+"oldValue") || !strings.HasSuffix(strings.TrimRight(ansi.Strip(rows[1]), " "), "…") {
		t.Fatalf("a cut row: %q", rows[1])
	}
	if w := lipgloss.Width(rows[1]); w != 58 {
		t.Fatalf("the cut row is %d wide", w)
	}
}

// The printed line keeps the first rows of a change and ctrl+o has them
// all; both light the same words on the rows the printed line shows. A run
// of changed rows that crosses the printed line's cut is kept to its end,
// and a removed row's partner is looked for near its own place only, so
// the rows past the cut cannot change it. (A reopened session draws a
// change's counts only, never its diff: the session log keeps the tool,
// its time and its error.)
func TestPrintedLineLightsWhatCtrlOLights(t *testing.T) {
	inColour(t)
	tail := []string{" 30 }", " … ", "-40     a := 1", "+40     a := 2", " 41     return a"}
	// The partner past row 20 is too far from the removed row's own
	// place: both pair it with the row just after it.
	far := []string{" 1 func run() {", "-2     total := price * qty + shipping", "+2     total := price * qty"}
	for i := 3; i < 22; i++ {
		far = append(far, fmt.Sprintf("+%d     step%d()", i, i))
	}
	far = append(far, "+22     total := price * qty + shipping + tax")
	// The partner past row 20 is six rows on: both pair it with that one.
	near := []string{" 1 func run() {"}
	for i := 2; i < 14; i++ {
		near = append(near, fmt.Sprintf(" %d     keep%d()", i, i))
	}
	near = append(near, "-14     total := price * qty + shipping", "+14     total := price * qty")
	for i := 15; i < 20; i++ {
		near = append(near, fmt.Sprintf("+%d     step%d()", i, i))
	}
	near = append(near, "+20     total := price * qty + shipping + tax")
	for _, c := range []struct {
		name    string
		rows    []string
		at      int    // the removed row the case is about
		partner int    // the row it pairs with
		litWord string // what is lit on the partner
	}{{"a partner too far", far, 1, 2, ""}, {"a partner six rows on", near, 13, 20, " + tax"}} {
		rows := append(append([]string(nil), c.rows...), tail...)
		e := edited("run.go", rows...)
		slim := slimTool(e)
		printed := strings.Split(slim.Diff, "\n")
		if len(printed) <= 20 || slim.DiffMore == 0 || len(printed)+slim.DiffMore != len(rows) {
			t.Fatalf("%s: the printed line keeps %d rows and %d more", c.name, len(printed), slim.DiffMore)
		}
		full, part := paintDiff(rows, "go"), paintDiff(printed, "go")
		for i := range printed {
			if fmt.Sprint(part[i].hot) != fmt.Sprint(full[i].hot) {
				t.Errorf("%s: row %d %q is lit %v printed, %v in ctrl+o", c.name, i, printed[i], part[i].hot, full[i].hot)
			}
		}
		if got := strings.Join(lit(rows, "go", c.partner), ""); got != c.litWord {
			t.Errorf("%s: the partner lights %q, want %q", c.name, got, c.litWord)
		}
		if c.litWord == "" && strings.Join(lit(rows, "go", c.at), "") != " + shipping" {
			t.Errorf("%s: the removed row lights %q", c.name, lit(rows, "go", c.at))
		}
		// Drawn, the two are the same, but for the line that counts the rows
		// left out; and a redraw at another width and back is the same.
		a, b := strings.Split(renderToolEnd(slim, 120, false), "\n"), strings.Split(renderToolEnd(e, 120, false), "\n")
		if len(a) != len(b) {
			t.Fatalf("%s: %d rows printed, %d whole", c.name, len(a), len(b))
		}
		for i := range a {
			if a[i] != b[i] && !strings.Contains(ansi.Strip(a[i]), "more lines") {
				t.Errorf("%s: row %d printed\n%q\nwhole\n%q", c.name, i, a[i], b[i])
			}
		}
		first := renderToolEnd(slim, 120, false)
		renderToolEnd(slim, 80, false)
		if again := renderToolEnd(slim, 120, false); again != first {
			t.Errorf("%s: redrawn at 80 and back:\n%s\nfirst:\n%s", c.name, again, first)
		}
	}
}

// The head line names where the change happened after its path, before
// the counts, as the edit tool says it.
func TestEditHeadNamesThePlace(t *testing.T) {
	for _, c := range [][2]string{
		{"server.go · in handleLogin · +7 -3 · no problems", "server.go · in handleLogin · +7 −3 · no problems"},
		{"server.go · removes legacyLogin · +0 -6 · 1 problem", "server.go · removes legacyLogin · +0 −6 · 1 problem"},
		{"server.go · adds limited and 2 more · +20 -0", "server.go · adds limited and 2 more · +20 −0"},
		{"server.go  +1 -1", "server.go · +1 −1"},
	} {
		e := edited("server.go", "-1 a", "+1 b")
		e.Display = c[0]
		head := strings.Split(ansi.Strip(renderToolEnd(e, 120, false)), "\n")[0]
		if !strings.HasSuffix(strings.TrimRight(head, " "), c[1]) {
			t.Errorf("%q: head %q", c[0], head)
		}
	}
}

// Every theme has the stronger fills on dark and light terminals: apart
// from the band they are drawn on, with the text readable over them, and
// apart in 256 colours too. A theme of the user's that gives its own bands
// gets fills made from them.
func TestWordFillsInEveryTheme(t *testing.T) {
	for _, th := range builtinThemes {
		for _, f := range [][2]string{{"diff_add_word_bg", "diff_add_bg"}, {"diff_remove_word_bg", "diff_remove_bg"}} {
			word, band, text := th.Colours[f[0]], th.Colours[f[1]], th.Colours["text"]
			for _, side := range [][3]string{{word.Light, band.Light, text.Light}, {word.Dark, band.Dark, text.Dark}} {
				if side[0] == "" || contrast(side[0], side[1]) < 1.1 {
					t.Errorf("%s %s %q is not apart from %q", th.Name, f[0], side[0], side[1])
				}
				if k := contrast(side[2], side[0]); k < 4.5 {
					t.Errorf("%s text on %s %s: %.2f", th.Name, f[0], side[0], k)
				}
			}
		}
		// The code's colours read on all four fills: 4.5:1 in mono and
		// ember, as the README says of them, and 3:1 in kyro.
		need := 4.5
		if th.Name == "kyro" {
			need = 3
		}
		for _, fill := range []string{"diff_add_bg", "diff_add_word_bg", "diff_remove_bg", "diff_remove_word_bg"} {
			for _, fg := range []string{"light", "ok", "purple", "orange", "dim", "text"} {
				f, b := th.Colours[fg], th.Colours[fill]
				for _, side := range [][2]string{{f.Light, b.Light}, {f.Dark, b.Dark}} {
					if k := contrast(side[0], side[1]); k < need {
						t.Errorf("%s %s %s on %s %s: %.2f", th.Name, fg, side[0], fill, side[1], k)
					}
				}
			}
		}
	}
	eachShade(t, func(t *testing.T, th Theme, dark bool) {
		if bgIndex(t, cAddWordBG) == bgIndex(t, cAddBG) || bgIndex(t, cDelWordBG) == bgIndex(t, cDelBG) {
			t.Errorf("the word fills are the bands in 256 colours")
		}
	})

	withProfile(t, termenv.TrueColor, true)
	applyTheme(Theme{Name: "mine", Colours: map[string]Shade{"diff_add_bg": sh("#F0FFF0", "#002200"), "ok": sh("#006600", "#00CC00")}})
	if got, want := hexOf(cAddWordBG), blend("#002200", "#00CC00", 0.25); got != want {
		t.Fatalf("a user's band: word fill %s, want %s", got, want)
	}
	if got := hexOf(cDelWordBG); got != "#6B1F26" {
		t.Fatalf("a band the theme leaves out keeps Kyro's word fill: %s", got)
	}
}

// On 16 colours, with no fills to spare, the changed words are drawn
// reversed, in the red or green the whole line has there.
func TestChangedWordsReversedIn16Colours(t *testing.T) {
	withProfile(t, termenv.ANSI, true)
	rows := strings.Split(renderToolEnd(edited("a.go", "-1 total := price * qty + oldValue", "+1 total := price * qty + newValue"), 80, false), "\n")
	if !strings.Contains(rows[1], "\x1b[7;91moldValue") || !strings.Contains(rows[2], "\x1b[7;92mnewValue") || strings.Count(rows[1], "\x1b[7;") != 1 {
		t.Fatalf("not reversed: %q", rows[1:3])
	}
}

// The box that asks before an edit shows the change the same way: the
// code's colours and the changed words lit.
func TestApprovalPreviewLightsTheChangedWords(t *testing.T) {
	m := fullModel(t, 120, 40)
	inColour(t)
	if err := os.WriteFile(filepath.Join(m.o.Root, "cli.py"), []byte("def main():\n    print('hi there')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, rows := m.changeLook(agent.PermissionRequest{Tool: "edit", Summary: "cli.py",
		Args: map[string]any{"file_path": "cli.py", "old_string": "print('hi there')", "new_string": "print('hello there')"}}, 100)
	all := strings.Join(rows, "\n")
	if !strings.Contains(all, sgrOf(hlStyle(hlKeyword))+"def") || !strings.Contains(all, on(hlString, cDelWordBG)+"hi") ||
		!strings.Contains(all, on(hlString, cAddWordBG)+"hello") || !strings.Contains(all, on(hlString, cAddBG)+" there'") {
		t.Fatalf("the preview: %q", rows)
	}
}

// allocated is how many bytes f allocates.
func allocated(f func()) uint64 {
	runtime.GC()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

// minifiedChange is a change to a 677 KB minified script on one line:
// 20,000 functions, with return a+1 made return a-1.
func minifiedChange(path string) agent.Event {
	var b strings.Builder
	for k := 0; k < 20000; k++ {
		fmt.Fprintf(&b, "function f%d(a){return a+%d};", k, k)
	}
	old := b.String()
	return edited(path, "-1 "+old, "+1 "+strings.ReplaceAll(old, "return a+1", "return a-1"))
}

// Finding the changed words costs little however big the change: only rows
// near the same place in a run are compared, rows too unlike in length are
// not, the comparing stops at a budget, and a row over 8 KiB is drawn plain.
func TestPairingStaysCheapOnBigChanges(t *testing.T) {
	var rows []string
	for i := 0; i < 5000; i++ {
		rows = append(rows, fmt.Sprintf("-%d     v%d := f(%d)", i+1, i, i))
	}
	for i := 0; i < 5000; i++ {
		rows = append(rows, fmt.Sprintf("+%d     v%d := g(%d)", i+1, i, i))
	}
	var paint []diffPaint
	if n := allocated(func() { paint = paintDiff(rows, "go") }); n >= 64<<20 {
		t.Errorf("a 5,000-line rewrite allocates %d MB", n>>20)
	}
	for i, want := range map[int]string{0: "f", 5000: "g"} {
		_, text := diffKind(rows[i])
		if len(paint[i].hot) != 1 || text[paint[i].hot[0][0]:paint[i].hot[0][1]] != want {
			t.Errorf("row %d %q: lit %v, want %q", i, rows[i], paint[i].hot, want)
		}
	}

	// 40 and 40 rows of 600 tokens each, all near one another.
	mk := func(seed int) string {
		var b strings.Builder
		for k := 0; k < 300; k++ {
			fmt.Fprintf(&b, "x%d ", (k*seed+k)%50)
		}
		return b.String()
	}
	rows = nil
	for i := 0; i < 40; i++ {
		rows = append(rows, fmt.Sprintf("-%d %s", i+1, mk(i+2)))
	}
	for i := 0; i < 40; i++ {
		rows = append(rows, fmt.Sprintf("+%d %s", i+1, mk(i+3)))
	}
	start := time.Now()
	if n := allocated(func() { paintDiff(rows, "") }); n >= 64<<20 || time.Since(start) >= 300*time.Millisecond {
		t.Errorf("40 and 40 long rows: %d MB in %v", n>>20, time.Since(start))
	}

	// A minified file's one line, through the printed line: drawn plain on
	// its band, as before colours.
	inColour(t)
	e := minifiedChange("a.js")
	var out string
	if n := allocated(func() { out = renderToolEnd(slimTool(e), 150, false) }); n >= 16<<20 {
		t.Errorf("the minified change allocates %d MB", n>>20)
	}
	rows = strings.Split(out, "\n")
	if !strings.Contains(rows[1], sgrOf(lipgloss.NewStyle().Background(cDelBG).Foreground(cText))+"function f0(a){return a+0};") ||
		strings.Contains(out, bgOf(cDelWordBG)) || strings.Contains(out, bgOf(cAddWordBG)) {
		t.Errorf("the minified rows are not plain: %q", rows[1:3])
	}
}

// ctrl+o cuts a long line into ↳ rows in one pass over its colours and
// marks, not one pass for each row.
func TestCtrlOOnALongLineIsQuick(t *testing.T) {
	e := minifiedChange("a.js")
	start := time.Now()
	rows := outputRows(&e, 150)
	if d := time.Since(start); d >= 300*time.Millisecond {
		t.Errorf("ctrl+o on the minified change takes %v", d)
	}
	if len(rows) < 2*677_000/150 {
		t.Errorf("only %d rows", len(rows))
	}
}

// A changed word with a bracket it opens takes in the closer that follows
// it, and one that closes a bracket opened just before it takes that in.
func TestLitWordsTakeInTheirBrackets(t *testing.T) {
	rows := []string{"-24     expires := time.Now().Unix() + 3600*1000", "+25     expires := time.Now().Add(time.Hour)"}
	if got := lit(rows, "go", 1); fmt.Sprint(got) != "[Add(time.Hour)]" {
		t.Errorf("an opened bracket: %q", got)
	}
	if got := hotRanges(tokensOf("f(a)"), []bool{true, true, false, false}); fmt.Sprint(got) != "[[1 4]]" {
		t.Errorf("a closed bracket: %v", got)
	}
	if got := hotRanges(tokensOf("call(x) + y"), []bool{true, false, false, false, true, true, true, true}); fmt.Sprint(got) != "[[4 7]]" {
		t.Errorf("a whole pair stays as it is: %v", got)
	}
}

// A row cut at the window's edge with a change past the cut lights its "…",
// so the row still shows that it changed.
func TestChangePastTheCutLightsTheEllipsis(t *testing.T) {
	inColour(t)
	pad := strings.Repeat("alpha beta gamma ", 8)
	e := edited("a.go", "-1 x := call("+pad+"oldTail)", "+1 x := call("+pad+"newTail)")
	rows := strings.Split(renderToolEnd(e, 80, false), "\n")
	for i, c := range [][2]lipgloss.TerminalColor{{cDelBG, cDelWordBG}, {cAddBG, cAddWordBG}} {
		if !strings.Contains(rows[1+i], sgrOf(lipgloss.NewStyle().Background(c[0]).Foreground(cText).Background(c[1]))+"…") {
			t.Errorf("row %d: %q", 1+i, rows[1+i])
		}
	}
	// A change before the cut leaves it on the band.
	e = edited("a.go", "-1 x := old("+pad+"tail)", "+1 x := new("+pad+"tail)")
	if rows := strings.Split(renderToolEnd(e, 80, false), "\n"); !strings.Contains(rows[1], sgrOf(lipgloss.NewStyle().Background(cDelBG).Foreground(cText))+"…") {
		t.Errorf("a change before the cut: %q", rows[1])
	}
	withProfile(t, termenv.ANSI, true)
	e = edited("a.go", "-1 x := call("+pad+"oldTail)", "+1 x := call("+pad+"newTail)")
	if rows := strings.Split(renderToolEnd(e, 80, false), "\n"); !strings.Contains(rows[1], "\x1b[7;91m…") {
		t.Errorf("16 colours: %q", rows[1])
	}
}

// Chinese and Japanese have no spaces between words: each wide character
// is compared on its own, so a changed word in a string lights that word,
// not the whole string.
func TestWideCharactersAreComparedOneByOne(t *testing.T) {
	rows := []string{"-5 msg := \"こんにちは世界、ログインしてください\" + suffix", "+5 msg := \"こんにちは世界、サインインしてください\" + suffix"}
	for i := range rows {
		got := strings.Join(lit(rows, "go", i), "")
		if got == "" || strings.Contains(got, "こんにちは") || strings.Contains(got, "してください") {
			t.Errorf("row %d lights %q", i, got)
		}
	}
}

// A line too narrow for where the change happened and its counts drops
// the place, keeping the counts and the report; a wide one keeps all three.
func TestNarrowHeadDropsThePlaceFirst(t *testing.T) {
	e := edited("internal/server/handlers/login.go", "-1 a", "+1 b")
	e.Display = "internal/server/handlers/login.go · removes legacyLogin · +0 -6 · 1 problem"
	head := func(w int) string {
		return strings.TrimRight(strings.Split(ansi.Strip(renderToolEnd(e, w, false)), "\n")[0], " ")
	}
	if h := head(80); !strings.HasSuffix(h, "+0 −6 · 1 problem") || strings.Contains(h, "removes") {
		t.Errorf("at 80: %q", h)
	}
	if h := head(120); !strings.Contains(h, "removes legacyLogin · +0 −6 · 1 problem") {
		t.Errorf("at 120: %q", h)
	}
}
