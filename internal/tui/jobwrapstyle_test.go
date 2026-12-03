package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A long log line wrapped in the job pane is dim on every row: the text
// after each ↳ keeps the colour the rest of the log has.
func TestJobPaneWrapsALongLineInDim(t *testing.T) {
	gcbTrueColour(t)
	long := `{"level":"error","time":"2026-11-27T10:02:11Z","msg":"request failed","path":"/api/notes/17","status":500,` +
		`"error":"sql: no rows in result set","trace":"notes.Get -> store.Find -> db.QueryRow","request_id":"7f3a9c2e"}`
	p := filepath.Join(t.TempDir(), "job-3.log")
	if err := os.WriteFile(p, []byte("[vite] ready in 312 ms\n"+long+"\n[vite] page reload src/App.tsx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := memoryModel(t)
	m.openWork()
	onAltScreen(m)
	const w = 70
	rows := m.jobDetail(tools.BackgroundItem{ID: 3, Kind: tools.KindShell, State: "exited 0", Command: "npm run dev", Log: p}, w)

	pieces := []string{ansi.Cut(long, 0, w)}
	for at := w; at < len(long); at += w - 2 {
		pieces = append(pieces, ansi.Cut(long, at, at+w-2))
	}
	if len(pieces) < 3 {
		t.Fatalf("the line wraps onto two ↳ rows or more: %d", len(pieces))
	}
	first := -1
	for i, r := range rows {
		if r == sDim.Render(pieces[0]) {
			first = i
		}
	}
	if first < 0 || first+len(pieces) > len(rows) {
		t.Fatalf("the line's first row is dim:\n%q", rows)
	}
	for k, piece := range pieces[1:] {
		got, want := rows[first+1+k], sFaint.Render("↳ ")+sDim.Render(piece)
		if got != want {
			t.Fatalf("row %d of the line is a faint ↳ and dim text:\n got %q\nwant %q", k+2, got, want)
		}
	}
	if next := rows[first+len(pieces)]; next != sDim.Render("[vite] page reload src/App.tsx") {
		t.Fatalf("the next line is dim too: %q", next)
	}
}

// The output viewer's labels stay dim on a ↳ row, and its other rows keep
// the default colour, the ↳ alone faint.
func TestOutputRowsStyleOnlyTheText(t *testing.T) {
	gcbTrueColour(t)
	long := "go: downloading " + strings.Repeat("github.com/example/module v1.2.3 ", 6) + "END"
	rows := outputRows(&agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Output: "exit_code: 1\nstdout:\n" + long}, 60)
	if rows[0] != sDim.Render("exit_code: 1") || rows[1] != sDim.Render("stdout:") {
		t.Fatalf("the labels are dim: %q", rows[:2])
	}
	if rows[2] != ansi.Cut(long, 0, 60) || rows[3] != sFaint.Render("↳ ")+ansi.Cut(long, 60, 118) {
		t.Fatalf("output text is drawn as it is after a faint ↳:\n%q", rows[2:4])
	}
}
