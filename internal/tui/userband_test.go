package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// onBackground says every cell of a drawn row has a background colour: no
// space between words is left on the terminal's own background.
func onBackground(row string) bool {
	bg := false
	for i := 0; i < len(row); {
		if strings.HasPrefix(row[i:], "\x1b]") { // OSC, up to its BEL
			j := strings.IndexByte(row[i:], '\a')
			if j < 0 {
				return false
			}
			i += j + 1
			continue
		}
		if strings.HasPrefix(row[i:], "\x1b[") {
			j := i + 2
			for j < len(row) && (row[j] >= '0' && row[j] <= '9' || row[j] == ';') {
				j++
			}
			p := row[i+2 : j]
			switch {
			case p == "" || p == "0" || p == "49":
				bg = false
			case strings.Contains(";"+p+";", ";48;"):
				bg = true
			}
			i = j + 1
			continue
		}
		if !bg {
			return false
		}
		i++
	}
	return true
}

func TestUserBandDrawsCodeAndHasNoHoles(t *testing.T) {
	inColour(t)
	out := renderUser("Run `go test ./...` and then `go vet ./...` on every package in the module, please, before you commit.", 60)
	if !strings.HasSuffix(out, "\n") {
		t.Fatal("the band is followed by one empty row")
	}
	rows := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(rows) < 2 || strings.Contains(ansi.Strip(out), "`") {
		t.Fatalf("band:\n%s", ansi.Strip(out))
	}
	for _, r := range rows {
		if !onBackground(r) || lipgloss.Width(r) != 60 {
			t.Fatalf("a row with a hole or the wrong width (%d): %q", lipgloss.Width(r), r)
		}
	}
	if chip := sgrOf(lipgloss.NewStyle().Foreground(cCyan).Background(cUserBG)); !strings.Contains(out, chip+"go") {
		t.Fatalf("code is not drawn as a chip on the band: %q", out)
	}
}

func TestPasteTokenIsAChip(t *testing.T) {
	out := ansi.Strip(renderUser("Why does this fail? [pasted text 1 · 3,000 lines · 260 KB] It worked yesterday.", 120))
	if strings.Contains(out, "[pasted text") || !strings.Contains(out, "▸ pasted text · 3,000 lines · 260 KB It worked") {
		t.Fatalf("%q", out)
	}
	// The stand-in counts as many cells as the chip: the row keeps its width.
	if r := strings.Split(out, "\n")[0]; ansi.StringWidth(r) != 120 {
		t.Fatalf("row width %d: %q", ansi.StringWidth(r), r)
	}
	// Cut across rows at a narrow width, the chip still reads whole.
	narrow := ansi.Strip(renderUser("[pasted text 2 · 12 lines · 900 B] [pasted text 3 · 1 line · 2.1 KB]", 30))
	if j := strings.Join(strings.Fields(narrow), ""); !strings.Contains(j, "▸pastedtext·12lines·900B▸pastedtext·1line·2.1KB") {
		t.Fatalf("narrow: %q", narrow)
	}
}

func TestLongMessageFolds(t *testing.T) {
	var lines []string
	for i := 1; i <= 60; i++ {
		lines = append(lines, fmt.Sprintf("log line %d", i))
	}
	out := ansi.Strip(renderUser(strings.Join(lines, "\n"), 80))
	rows := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(rows) > 11 || !strings.HasPrefix(rows[0], " › log line 1") || strings.TrimSpace(rows[8]) != "… 50 more lines" ||
		strings.TrimSpace(rows[10]) != "log line 60" {
		t.Fatalf("%d rows:\n%s", len(rows), out)
	}
	// Twelve rows or fewer show whole.
	if n := strings.Count(renderUser(strings.Join(lines[:12], "\n"), 80), "\n"); n != 12 {
		t.Fatalf("12 lines: %d rows", n)
	}
}

func TestAskLineDrawsCode(t *testing.T) {
	s := toolSummaryLine(askEvent("When `notes list --tag WORD` shows the notes, what numbers?"), 120)
	if strings.Contains(ansi.Strip(s), "`") || !strings.Contains(ansi.Strip(s), "notes list --tag WORD") {
		t.Fatalf("%q", ansi.Strip(s))
	}
}
