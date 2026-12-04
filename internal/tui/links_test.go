package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// linksOn has links written, as on a terminal.
func linksOn(t *testing.T) {
	t.Helper()
	old := hyperlinks
	hyperlinks = func() bool { return true }
	t.Cleanup(func() { hyperlinks = old })
}

// catchOpen keeps what would be opened.
func catchOpen(t *testing.T) *[]string {
	t.Helper()
	var got []string
	oldOpen, oldCan := openTarget, canOpenHere
	openTarget = func(target string) error { got = append(got, target); return nil }
	canOpenHere = func() (bool, string) { return true, "" }
	t.Cleanup(func() { openTarget, canOpenHere = oldOpen, oldCan })
	return &got
}

// Links are written only to a terminal, and never to a dumb one.
func TestLinksOnlyOnATerminal(t *testing.T) {
	env := func(term string) func(string) string {
		return func(k string) string {
			if k == "TERM" {
				return term
			}
			return ""
		}
	}
	if linksFor(env("xterm-256color"), false) || linksFor(env("dumb"), true) {
		t.Fatal("links written where they must not be")
	}
	if !linksFor(env("xterm-256color"), true) || !linksFor(env(""), true) {
		t.Fatal("no links on a terminal")
	}
	// Tests write to no terminal: nothing Kyro draws holds a link.
	if s := renderReply("see https://example.com/docs and [the guide](https://example.com/g)", 80); strings.Contains(s, "\x1b]8;") {
		t.Fatalf("a link with no terminal: %q", s)
	}
	if s := hyperlink("https://example.com", "x"); s != "x" {
		t.Fatalf("%q", s)
	}
}

// A link's marks take no cells: the screen's measure, cutting a line and
// fitting a row read only its text, and a cut line still closes it.
func TestLinkMarksTakeNoCells(t *testing.T) {
	linksOn(t)
	l := hyperlink("https://example.com/a", "abc") + " tail"
	if cells(l) != 8 || cellWidth(l) != 8 {
		t.Fatalf("measured %d", cells(l))
	}
	if lo, hi := tea.CellRange(l); lo != 8 || hi != 8 {
		t.Fatalf("range %d %d", lo, hi)
	}
	cut := cutTo(l, 2, "…")
	if ansi.Strip(cut) != "a…" || !strings.Contains(cut, linkClose) {
		t.Fatalf("cut %q", cut)
	}
	if fitRow(l, 5) == l || !strings.Contains(fitRow(l, 5), linkClose) {
		t.Fatalf("fitted %q", fitRow(l, 5))
	}
	// Nothing that could end the mark goes in it.
	for _, bad := range []string{"https://x/\x1b]0;t\x07", "https://x/a b", "https://x/\u009c", "", "https://x/\x07"} {
		if hyperlink(bad, "t") != "t" {
			t.Errorf("%q made a link", bad)
		}
	}
}

// A web address in a reply is a link to the whole address, without the
// full stop after it, and a Markdown link goes to its address. Wrapped
// over rows, each row closes the link it opened, so nothing after it on
// the row is part of it, and each part goes to the whole address.
func TestRepliesLinkTheirAddresses(t *testing.T) {
	linksOn(t)
	s := renderReply("Read https://example.com/docs/start. Or [the guide](https://example.com/guide).", 100)
	if !strings.Contains(s, linkOpen+"https://example.com/docs/start"+linkEnd) || strings.Contains(s, "start."+linkEnd) {
		t.Fatalf("the address: %q", s)
	}
	if !strings.Contains(s, linkOpen+"https://example.com/guide"+linkEnd) {
		t.Fatalf("the Markdown link: %q", s)
	}
	long := "https://example.com/" + strings.Repeat("segment/", 20) + "end"
	rows := strings.Split(balanceLinks(renderReply("Here: "+long, 40)), "\n")
	parts := 0
	for _, r := range rows {
		if !strings.Contains(r, "\x1b]8;") {
			continue
		}
		parts++
		if openAtEnd(r) != "" {
			t.Errorf("row left open: %q", r)
		}
		if !strings.Contains(r, linkOpen+long+linkEnd) {
			t.Errorf("a part does not go to the whole address: %q", r)
		}
	}
	if parts < 3 {
		t.Fatalf("the address over %d rows: %q", parts, rows)
	}
}

// linkURLs finds addresses in a styled line, keeps its styles and leaves
// what is not an address alone.
func TestLinkURLsInStyledLines(t *testing.T) {
	linksOn(t)
	in := sDim.Render("fetched ") + "https://exam" + sBold.Render("ple.org/x") + ", then (http://localhost:5173/)"
	out := linkURLs(in)
	if ansi.Strip(out) != ansi.Strip(in) {
		t.Fatalf("text changed: %q", ansi.Strip(out))
	}
	if !strings.Contains(out, linkOpen+"https://example.org/x"+linkEnd) || !strings.Contains(out, linkOpen+"http://localhost:5173/"+linkEnd) {
		t.Fatalf("%q", out)
	}
	if strings.Count(out, linkClose) != 2 {
		t.Fatalf("closes: %q", out)
	}
	for _, plain := range []string{"no address here", "http:// alone", "https://nohost"} {
		if linkURLs(plain) != plain {
			t.Errorf("%q changed", plain)
		}
	}
}

// linkAt finds the link on a cell of a row, after moves to a column.
func TestLinkAt(t *testing.T) {
	linksOn(t)
	row := "ab " + hyperlink("https://x.org", sAccent.Render("link")) + " c" + "\x1b[12G" + hyperlink("file:///tmp/f", "f")
	for x, want := range map[int]string{0: "", 2: "", 3: "https://x.org", 6: "https://x.org", 7: "", 11: "file:///tmp/f", 12: ""} {
		if got := linkAt(row, x); got != want {
			t.Errorf("cell %d: %q, want %q", x, got, want)
		}
	}
}

// In the full window a click on a link opens it with the system's opener;
// a drag over it selects and opens nothing. Files open by their path.
func TestClickOpensALink(t *testing.T) {
	linksOn(t)
	opened := catchOpen(t)
	catchCopy(t)
	m := fullModel(t, 160, 45)
	m.emit(func(w int) string { return renderReply("See https://example.com/page for more.", w) })
	y := rowOf(m, "example.com/page")
	x := strings.Index(strings.Split(ansi.Strip(m.View()), "\n")[y], "example.com")
	press(m, x, y)
	drag(m, x+6, y)
	release(m, x+6, y)
	if len(*opened) != 0 {
		t.Fatalf("a drag opened %q", *opened)
	}
	press(m, x, y)
	release(m, x, y)
	if len(*opened) != 1 || (*opened)[0] != "https://example.com/page" {
		t.Fatalf("opened %q", *opened)
	}

	// The changed files in the sidebar are links to them.
	m.setChanges([]snapshot.Change{{Path: "src/app.go", Added: 3}})
	m.sideAt = m.sideAt.Add(-1e9)
	y = rowOf(m, "src/app.go")
	row := strings.Split(ansi.Strip(m.View()), "\n")[y]
	x = strings.Index(row, "src/app.go")
	if !strings.Contains(m.View(), linkOpen+fileURL(m.o.Root, "src/app.go")+linkEnd) {
		t.Fatal("the changed file is not a link")
	}
	press(m, cells(row[:x]), y)
	release(m, cells(row[:x]), y)
	if len(*opened) != 2 || (*opened)[1] != filepath.Join(m.o.Root, "src/app.go") {
		t.Fatalf("opened %q", *opened)
	}

	// Where nothing opens (over SSH), the box says why.
	canOpenHere = func() (bool, string) { return false, "over SSH" }
	press(m, cells(row[:x]), y)
	release(m, cells(row[:x]), y)
	if len(*opened) != 2 || !strings.Contains(m.ta.Placeholder, "over SSH") {
		t.Fatalf("opened %q; the box says %q", *opened, m.ta.Placeholder)
	}
}

// The turn's list of changed files links each one.
func TestChangedLineLinksTheFiles(t *testing.T) {
	linksOn(t)
	root := t.TempDir()
	s := changedLine([]snapshot.Change{{Path: "a.go", Added: 1}, {Path: "b/c.go", Removed: 2}}, root, 120)
	for _, p := range []string{"a.go", "b/c.go"} {
		if !strings.Contains(s, linkOpen+fileURL(root, p)+linkEnd) {
			t.Errorf("%s is not a link: %q", p, s)
		}
	}
	if ansi.Strip(s) != "Changed 2 files · a.go +1 · b/c.go −2" {
		t.Fatalf("%q", ansi.Strip(s))
	}
}

// The screenshot's line links the picture it saved; a web address in a
// tool's line or its output is a link.
func TestToolLinesLinkWhatTheyName(t *testing.T) {
	linksOn(t)
	shot := filepath.Join(t.TempDir(), "shot.png")
	s := renderToolEnd(agent.Event{Kind: agent.EvToolEnd, Tool: "screenshot", Summary: "http://localhost:3000/", Display: "1280×800", Link: shot}, 120, false)
	if !strings.Contains(s, linkOpen+fileURL("", shot)+linkEnd) {
		t.Fatalf("the picture is not a link: %q", s)
	}
	if !strings.Contains(s, linkOpen+"http://localhost:3000/"+linkEnd) {
		t.Fatalf("the page is not a link: %q", s)
	}
	s = renderToolEnd(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "npm run dev", Output: "  Local:   http://localhost:5173/\n  ready"}, 120, false)
	if !strings.Contains(s, linkOpen+"http://localhost:5173/"+linkEnd) {
		t.Fatalf("the output's address is not a link: %q", s)
	}
	// The output viewer links them too.
	rows := outputRows(&agent.Event{Tool: "web_search", Output: "1. Title\n   https://example.com/result"}, 80)
	if !strings.Contains(strings.Join(rows, "\n"), linkOpen+"https://example.com/result"+linkEnd) {
		t.Fatalf("the viewer: %q", rows)
	}
}

// A running job's address is read from its last lines, or from the start
// of its log once those have moved on; every address on the machine opens
// as localhost.
func TestRunningJobsLinkTheirAddress(t *testing.T) {
	for in, want := range map[string]string{
		"  ➜  Local:   http://localhost:5173/":    "http://localhost:5173/",
		"Listening on http://0.0.0.0:8000.":       "http://localhost:8000",
		"serving at http://[::]:3000/app":         "http://localhost:3000/app",
		"\x1b[32mready\x1b[0m http://127.0.0.1:9": "http://127.0.0.1:9",
		"see https://example.com":                 "",
	} {
		if got := localAddress([]string{in}); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	linksOn(t)
	m := fullModel(t, 160, 45)
	log := filepath.Join(t.TempDir(), "job.log")
	os.WriteFile(log, []byte("> vite\n\n  Local: http://localhost:5173/\n"), 0o600)
	it := tools.BackgroundItem{ID: 4, Kind: tools.KindShell, Running: true, Log: log, Tail: []string{"page reload src/App.tsx"}}
	if got := m.jobAddr(it); got != "http://localhost:5173/" {
		t.Fatalf("from the log: %q", got)
	}
	it.Log = ""
	if got := m.jobAddr(it); got != "http://localhost:5173/" {
		t.Fatalf("kept: %q", got)
	}
	it.Running = false
	if got := m.jobAddr(it); got != "" {
		t.Fatalf("an ended job: %q", got)
	}
}

// balanceLinks leaves lines without links alone and closes and reopens a
// link over line breaks.
func TestBalanceLinks(t *testing.T) {
	if s := "plain\nlines"; balanceLinks(s) != s {
		t.Fatal("changed")
	}
	s := balanceLinks("a " + linkOpen + "https://x.org" + linkEnd + "one\ntwo" + linkClose + " b")
	want := "a " + linkOpen + "https://x.org" + linkEnd + "one" + linkClose + "\n" + linkOpen + "https://x.org" + linkEnd + "two" + linkClose + " b"
	if s != want {
		t.Fatalf("%q", s)
	}
}

// In the full window a link wrapped over rows is closed on each row before
// the scrollbar and the sidebar, and every row is still the window's
// width by the screen's measure. A running job's address is a row of its
// own in the sidebar.
func TestFullWindowRowsCloseTheirLinks(t *testing.T) {
	linksOn(t)
	m := fullModel(t, 160, 45)
	long := "https://example.com/" + strings.Repeat("path/", 40) + "end"
	m.emit(func(w int) string { return renderReply("The page: "+long+" and on.", w) })
	m.fr.bgItems = func() []tools.BackgroundItem {
		return []tools.BackgroundItem{{ID: 2, Kind: tools.KindShell, Running: true, Command: "npm run dev", Tail: []string{"  Local: http://localhost:5173/"}}}
	}
	m.sideAt = m.sideAt.Add(-1e9)
	v := m.View()
	if !strings.Contains(v, linkOpen+"http://localhost:5173/"+linkEnd) {
		t.Fatal("the job's address is not a link in the sidebar")
	}
	rows, parts := strings.Split(v, "\n"), 0
	for i, r := range rows {
		if w := tea.CellWidth(r); w > 160 {
			t.Errorf("row %d is %d wide", i, w)
		}
		if strings.Contains(r, long) {
			parts++
		}
		// A row may hold several links; none is open where the row ends,
		// and the reply's is closed before the rule beside the sidebar.
		if openAtEnd(r) != "" {
			t.Errorf("row %d ends inside a link: %q", i, r)
		}
		if strings.Contains(r, long) && linkAt(r, m.contentWidth()+1) != "" {
			t.Errorf("row %d: the rule is part of the link", i)
		}
	}
	if parts < 2 {
		t.Fatalf("the address is on %d rows", parts)
	}
}

// A link a table cell wraps over is closed at the end of each of its
// pieces: a click on the cell beside it, on that row or the rows below,
// opens nothing, and a click on the link opens it.
func TestTableCellLinksStayInTheirCell(t *testing.T) {
	linksOn(t)
	opened := catchOpen(t)
	catchCopy(t)
	m := fullModel(t, 80, 30)
	m.emit(func(w int) string {
		return renderReply("| Name | Where | Note |\n|---|---|---|\n| alpha | read [the full documentation page for this](https://example.com/docs/a/very/long/page/path) first, then come back here to carry on with the rest of it | plainnote and some more words that make this cell wide enough to squeeze |", w)
	})
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	y := rowOf(m, "plainnote")
	if y < 0 {
		t.Fatalf("no table row: %q", lines)
	}
	click := func(x, y int) {
		press(m, x, y)
		release(m, x, y)
	}
	x := cells(lines[y][:strings.Index(lines[y], "plainnote")])
	click(x, y)
	// The note's next piece, on the row below, is beside the link's.
	if n := strings.LastIndex(lines[y+1], "│"); n >= 0 {
		click(cells(lines[y+1][:n])+2, y+1)
	}
	if len(*opened) != 0 {
		t.Fatalf("a click beside the link opened %q", *opened)
	}
	for i, r := range strings.Split(m.View(), "\n") {
		if openAtEnd(r) != "" {
			t.Errorf("row %d ends inside a link: %q", i, r)
		}
	}
	click(cells(lines[y][:strings.Index(lines[y], "the full")]), y)
	if len(*opened) != 1 || (*opened)[0] != "https://example.com/docs/a/very/long/page/path" {
		t.Fatalf("a click on the link opened %q", *opened)
	}
}

// A file the system's opener would run is never opened: a program, a
// script, a shortcut or an installer on Windows (and what PATHEXT names),
// an app, a command or a workflow on macOS, a launcher elsewhere, a file
// that may be run on every system but Windows, and a link to any of them.
func TestFilesThatWouldRunAreNotOpened(t *testing.T) {
	t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.FOO")
	dir := t.TempDir()
	tool := filepath.Join(dir, "tool")
	os.WriteFile(tool, []byte("#!/bin/sh\n"), 0o755)
	notes := filepath.Join(dir, "notes.txt")
	os.WriteFile(notes, []byte("notes"), 0o644)
	link := filepath.Join(dir, "readme.md")
	os.WriteFile(filepath.Join(dir, "deploy.command"), []byte("echo hi\n"), 0o644)
	type check struct {
		goos, path string
		runs       bool
	}
	var more []check
	// Execute bits and links are read only where the system has them.
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(dir, "deploy.command"), link); err != nil {
			t.Fatal(err)
		}
		more = []check{{"darwin", tool, true}, {"darwin", link, true}, {"linux", tool, true}}
	}
	for _, c := range append([]check{
		{"windows", `C:\proj\build.bat`, true},
		{"windows", `C:\proj\Setup.CMD`, true},
		{"windows", `C:\proj\app.js`, true},
		{"windows", `C:\proj\check.vbs`, true},
		{"windows", `C:\proj\tool.exe`, true},
		{"windows", `C:\proj\run.py`, true},
		{"windows", `C:\proj\x.ps1`, true},
		{"windows", `C:\proj\site.url`, true},
		{"windows", `C:\proj\build.bat. `, true},
		{"windows", `C:\proj\thing.foo`, true},
		{"windows", `C:\proj\main.go`, false},
		{"windows", `C:\proj.d\README`, false},
		{"windows", tool, false},
		{"darwin", "/proj/deploy.command", true},
		{"darwin", "/proj/Thing.app", true},
		{"darwin", "/proj/x.workflow", true},
		{"darwin", "/proj/app.js", false},
		{"darwin", notes, false},
		{"linux", "/proj/kyro.desktop", true},
		{"linux", "/proj/app.jar", true},
		{"linux", notes, false},
		{"linux", "/proj/build.bat", false},
		{"freebsd", "/proj/kyro.desktop", true},
	}, more...) {
		if got := wouldRun(c.goos, c.path); got != c.runs {
			t.Errorf("%s %s: would run %v", c.goos, c.path, got)
		}
	}

	// A click on a changed file that would run here opens nothing, and the
	// box says why; one that would not is opened.
	linksOn(t)
	opened := catchOpen(t)
	catchCopy(t)
	m := fullModel(t, 160, 45)
	name := map[string]string{"windows": "build.bat", "darwin": "deploy.command"}[runtime.GOOS]
	if name == "" {
		name = "run.sh"
	}
	os.WriteFile(filepath.Join(m.o.Root, name), []byte("echo hi\n"), 0o755)
	m.setChanges([]snapshot.Change{{Path: name, Added: 1}})
	m.sideAt = m.sideAt.Add(-1e9)
	y := rowOf(m, name)
	row := strings.Split(ansi.Strip(m.View()), "\n")[y]
	x := cells(row[:strings.Index(row, name)])
	press(m, x, y)
	release(m, x, y)
	if len(*opened) != 0 || !strings.Contains(m.ta.Placeholder, "Not opened (it would run): ") || !strings.Contains(m.ta.Placeholder, name) {
		t.Fatalf("opened %q; the box says %q", *opened, m.ta.Placeholder)
	}
	m.openLink(fileURL(m.o.Root, "notes.txt"))
	if len(*opened) != 1 || (*opened)[0] != filepath.Join(m.o.Root, "notes.txt") {
		t.Fatalf("opened %q", *opened)
	}
}
