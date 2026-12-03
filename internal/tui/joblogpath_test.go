package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A cut job log's pane names the log's file whole and says where the
// earlier lines are, at the narrowest pane the work view draws and at the
// pane of an 80 column terminal: no row is cut short with an ellipsis.
func TestWorkViewJobPaneNamesTheWholeLogFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "notes-1a2b3c4d", "scratch-for-the-dev-server")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i := 1; i <= jobLines+1000; i++ {
		fmt.Fprintf(&b, "GET /api/notes/%d 200 OK in 3ms\n", i)
	}
	p := filepath.Join(dir, "job-1-2701829593.log")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	name := tildify(p)
	if len(name) <= 49 {
		t.Fatalf("the log's name must be wider than the pane: %q", name)
	}
	j := tools.BackgroundItem{ID: 1, Kind: tools.KindShell, State: "exited 0", Command: "npm run dev", Log: p}

	// 80 columns draw a pane 49 cells wide; 60, the fewest the view
	// lays out, draw one 36 wide.
	for _, cols := range []int{80, 60} {
		W := max(cols-1, 60)
		w := W - min(44, W/3) - 3 - 1
		m := memoryModel(t)
		m.openWork()
		onAltScreen(m)
		rows := m.jobDetail(j, w)
		at := -1
		for i, r := range rows {
			if ansi.StringWidth(r) > w {
				t.Fatalf("pane %d wide: row %d is %d cells: %q", w, i, ansi.StringWidth(r), ansi.Strip(r))
			}
			if ansi.Strip(r) == "OUTPUT" {
				at = i
			}
		}
		// Drawn as the work view draws its pane, every row whole.
		for i, r := range scrollRows(rows, 0, len(rows)+1, w+2) {
			if plain := strings.TrimRight(ansi.Strip(r), " ┃"); strings.HasSuffix(plain, "…") {
				t.Fatalf("pane %d wide: row %d is cut: %q", w, i, plain)
			}
		}
		if at < 0 {
			t.Fatalf("pane %d wide: no OUTPUT row:\n%s", w, paneText(rows))
		}
		// The rows after OUTPUT, up to the note, are the file's name.
		var named, note []string
		i := at + 1
		for ; i < len(rows) && !strings.HasPrefix(ansi.Strip(rows[i]), "… "); i++ {
			named = append(named, ansi.Strip(rows[i]))
		}
		if got := strings.Join(named, ""); got != name {
			t.Fatalf("pane %d wide: the log's name is shown whole:\n got %q\nwant %q", w, got, name)
		}
		if len(named) < 2 {
			t.Fatalf("pane %d wide: a name wider than the pane goes on to a second row: %q", w, named)
		}
		for ; i < len(rows) && !strings.HasPrefix(ansi.Strip(rows[i]), "GET "); i++ {
			note = append(note, ansi.Strip(rows[i]))
		}
		if got := strings.Join(note, " "); got != "… the earlier lines are in the file above" {
			t.Fatalf("pane %d wide: the note is shown whole: %q", w, got)
		}
		if i == len(rows) || ansi.Strip(rows[i]) != fmt.Sprintf("GET /api/notes/%d 200 OK in 3ms", 1001) {
			t.Fatalf("pane %d wide: the log follows the note from its first line kept:\n%.400s", w, paneText(rows[at:]))
		}
	}
}

// A log that is not cut names its file the same way, and no note follows.
func TestWorkViewJobPaneNamesTheLogFileOfAShortLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "notes-1a2b3c4d", "job-2-918273645.log")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("[vite] ready in 312 ms\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := memoryModel(t)
	m.openWork()
	onAltScreen(m)
	j := tools.BackgroundItem{ID: 2, Kind: tools.KindShell, State: "exited 0", Command: "npm run dev", Log: p}
	rows := m.jobDetail(j, 36)
	text := paneText(rows)
	if strings.Contains(text, "earlier lines") || !strings.Contains(text, "[vite] ready in 312 ms") {
		t.Fatalf("a whole log has no note:\n%s", text)
	}
	if !strings.Contains(strings.ReplaceAll(text, "\n", ""), tildify(p)) {
		t.Fatalf("the log's name is shown whole:\n%s", text)
	}
}
