package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The widths nextChar gives a line's characters add up to the width the
// rest of the screen measures the line at.
func TestNextCharMeasuresAsTheScreenDoes(t *testing.T) {
	for _, s := range []string{
		"plain ascii text",
		"表表表 and 日志",
		"é café",
		"👨‍👩‍👧 family",
		"🇬🇧 flag",
		"❤️ heart",
		"1️⃣ keycap",
		"bell\a del\x7f nul\x00 cr\r",
		"bad \xff byte \xe6\x97",
		"😀😀😀",
	} {
		n := 0
		for i := 0; i < len(s); {
			size, w := nextChar(s[i:])
			if size <= 0 {
				t.Fatalf("%q: no progress at byte %d", s, i)
			}
			i, n = i+size, n+w
		}
		if want := cells(s); n != want {
			t.Fatalf("%q: the characters add up to %d cells, the line is %d", s, n, want)
		}
	}
}

// wideLine is text whose characters are two cells wide, so that a room of
// an odd width cannot be filled exactly.
func wideLine(n int) string { return strings.Repeat("表日志", n/3) + "END" }

// checkWrapped checks rows that draw one line: none is wider than its room
// (w for the first, w-2 after the ↳), none is cut with an ellipsis, and the
// text of the rows joined is the line.
func checkWrapped(t *testing.T, what string, rows []string, line string, w int) {
	t.Helper()
	var got strings.Builder
	for i, r := range rows {
		plain := ansi.Strip(r)
		if strings.HasSuffix(strings.TrimRight(plain, " "), "…") {
			t.Fatalf("%s: row %d ends in an ellipsis: %q", what, i+1, plain)
		}
		room := w
		if i > 0 {
			if !strings.HasPrefix(plain, "↳ ") {
				t.Fatalf("%s: row %d starts with ↳: %q", what, i+1, plain)
			}
			plain, room = strings.TrimPrefix(plain, "↳ "), w-2
		}
		if n := ansi.StringWidth(plain); n > room {
			t.Fatalf("%s: row %d holds %d cells in a room of %d: %q", what, i+1, n, room, plain)
		}
		got.WriteString(plain)
	}
	if got.String() != line {
		t.Fatalf("%s: the rows join up to the line:\n got %q\nwant %q", what, got.String(), line)
	}
}

// A line of wide characters wraps without splitting or dropping one, at an
// odd room as at an even one.
func TestWrapRowKeepsWideCharactersWhole(t *testing.T) {
	for _, w := range []int{8, 9, 20, 21, 49, 76, 77, 111, 120} {
		line := wideLine(3 * w)
		rows := wrapRow(line, w)
		if len(rows) < 3 {
			t.Fatalf("width %d: the line wraps onto two ↳ rows or more: %d", w, len(rows))
		}
		checkWrapped(t, "wrapRow", rows, line, w)
	}
	rows := wrapRow(strings.Repeat("表", 30), 21)
	if ansi.StringWidth(rows[0]) != 20 || ansi.StringWidth(ansi.Strip(rows[1])) != 2+18 {
		t.Fatalf("a wide character that does not fit leaves its cell empty: %q", rows[:2])
	}
	emoji := strings.Repeat("😀", 7) + "👨‍👩‍👧" + strings.Repeat("😀", 7)
	checkWrapped(t, "emoji", wrapRow(emoji, 9), emoji, 9)
}

// paneBody is the text of scrolled rows, without the space before each and
// the scrollbar column after it.
func paneBody(rows []string, w int) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = ansi.Cut(r, 1, w-1)
	}
	return out
}

// The output viewer draws a long line of wide characters whole at an odd
// terminal width and at an even one.
func TestOutputViewerWrapsWideCharactersWhole(t *testing.T) {
	for _, width := range []int{80, 81, 120, 121} {
		m := fullModel(t, width, 24)
		line := wideLine(width) + strings.Repeat("表", width/2)
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "cat notes.txt", Display: "exit 0 · 0.1s", Output: "exit_code: 0\nstdout:\n" + line})
		m.View()
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
		if m.work == nil || m.work.out == nil {
			t.Fatal("ctrl+o opens the output viewer")
		}
		W, _, bodyH := m.outSize()
		w := W - 3
		rows := outputRows(m.work.out.list[m.work.out.at].ev, w)
		if len(rows) < 4 || ansi.Strip(rows[1]) != "stdout:" {
			t.Fatalf("width %d: the labels, then the line on two rows or more: %q", width, rows)
		}
		checkWrapped(t, "output rows", rows[2:], line, w)
		shown := paneBody(scrollRows(rows, 0, bodyH, W-1), W-1)
		checkWrapped(t, "viewer", trimRows(shown[2:len(rows)]), line, w)

		v := ansi.Strip(m.View())
		if strings.Contains(v, "表…") || strings.Contains(v, "志…") || strings.Contains(v, "日…") {
			t.Fatalf("width %d: no row of the viewer is cut:\n%s", width, v)
		}
		for i, l := range strings.Split(m.View(), "\n") {
			if n := ansi.StringWidth(l); n > width {
				t.Fatalf("width %d: row %d is %d wide", width, i, n)
			}
		}
	}
}

// trimRows takes off the padding scrollRows adds after each row.
func trimRows(rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = strings.TrimRight(r, " ")
	}
	return out
}

// The work view's job pane draws a long log line of wide characters whole,
// at the pane widths of a 160 by 45 and an 80 by 24 window and at even ones.
func TestJobPaneWrapsWideCharactersWhole(t *testing.T) {
	line := strings.Repeat("日志", 100) + "END"
	p := filepath.Join(t.TempDir(), "job-5.log")
	if err := os.WriteFile(p, []byte("server starting\n"+line+"\nready\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, pw := range []int{111, 49, 120, 50} {
		m := memoryModel(t)
		m.openWork()
		onAltScreen(m)
		rows := m.jobDetail(tools.BackgroundItem{ID: 5, Kind: tools.KindShell, State: "exited 0", Command: "./serve", Log: p}, pw)
		first := -1
		for i, r := range rows {
			if strings.HasPrefix(ansi.Strip(r), "日志日志") {
				first = i
				break
			}
		}
		if first < 0 {
			t.Fatalf("pane width %d: the line is in the pane:\n%q", pw, rows)
		}
		end := first + 1
		for end < len(rows) && strings.HasPrefix(ansi.Strip(rows[end]), "↳ ") {
			end++
		}
		if end >= len(rows) || ansi.Strip(rows[end]) != "ready" {
			t.Fatalf("pane width %d: the next line follows the wrapped one: %q", pw, rows[first:])
		}
		checkWrapped(t, "job rows", rows[first:end], line, pw)
		shown := paneBody(scrollRows(rows, 0, len(rows)+1, pw+2), pw+2)
		checkWrapped(t, "job pane", trimRows(shown[first:end]), line, pw)
	}
}
