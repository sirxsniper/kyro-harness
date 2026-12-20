package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// boxText is a box's rows as the terminal shows them, without the border,
// the pad spaces after it and the spaces at their ends.
func boxText(box string, pad int) []string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(box), "\n") {
		l = strings.TrimSpace(l)
		if l, ok := strings.CutPrefix(l, "│"+strings.Repeat(" ", pad)); ok {
			out = append(out, strings.TrimRight(strings.TrimSuffix(l, "│"), " "))
		}
	}
	return out
}

// A box row too wide for its box wraps at spaces and keeps the rest of
// its spacing: a titled box keeps the two spaces after its title at every
// width (the conversation is 79 columns wide at 80, 115 at 160 and 153 at
// 203), and a row laid out in columns, as /connect lays out its servers,
// keeps its columns on each row it takes.
func TestBoxRowsKeepTheirSpacing(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	titled := func(w int) string {
		return boxLook{border: cBad, width: max(w-2, 40), padX: 1}.draw(sBad.Bold(true).Render("▲ A BOX WITH A TITLE") + "  Kyro runs commands and changes files without asking, even deleting, pushing or stopping, but asks before changing its own files, and says so in more words than one row holds.")
	}
	for _, w := range []int{60, 79, 100, 110, 115, 153, 160, 203} {
		rows := boxText(titled(w), 1)
		if len(rows) == 0 || !strings.HasPrefix(rows[0], "▲ A BOX WITH A TITLE  Kyro runs commands") {
			t.Errorf("%d columns: the banner's first row is %q", w, rows)
		}
		for _, r := range rows {
			if strings.HasPrefix(r, " ") {
				t.Errorf("%d columns: a wrapped row starts with the space it broke at: %q", w, r)
			}
		}
	}

	row := fmt.Sprintf("%s %-14s %-20s %-34s %8s   %s", sOK.Render("●"), "local", "OpenAI-compatible", "http://192.168.1.20:8080/v1", "12 ms", "no key")
	exa := fmt.Sprintf("%s %-14s %-20s %-34s %8s   %s", sDim.Render("○"), "Exa", "web search, fetch", "https://mcp.exa.ai/mcp", "", "free, no key")
	box := boxLook{border: cLine, width: 76, padX: 2, padY: 1}.draw(row + "\n" + exa)
	got := boxText(box, 2)
	want := []string{"", "● local          OpenAI-compatible    http://192.168.1.20:8080/v1", "12 ms   no key", "○ Exa            web search, fetch    https://mcp.exa.ai/mcp", "free, no key", ""}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the columns of a row wider than its box:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, l := range strings.Split(box, "\n") {
		if cells(l) != 78 {
			t.Errorf("a row of the box is %d cells, not 78: %q", cells(l), ansi.Strip(l))
		}
	}
}

// For text every terminal draws at one width, a box row wraps where the
// boxes drawn by lipgloss wrapped it, with the same spaces: runs of spaces
// inside a row, a space with a background kept in its word, a hyphen as a
// place to break, a word longer than the row broken at its edge. A style
// that runs over a break is closed at the end of the row and opened again
// on the next.
func TestBoxWrapBreaksWhereLipglossDid(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	bold := lipgloss.NewStyle().Bold(true)
	band := lipgloss.NewStyle().Background(lipgloss.Color("#303030"))
	rows := []string{
		"name           kind                  address                             12 ms   no key",
		"one two  three   four    five     six      seven       eight         nine",
		bold.Render("▲ BYPASS PERMISSIONS") + "  Kyro will not ask you anything: not before deleting, pushing or stopping.",
		"a well-known self-hosted open-source server, with a long-winded name",
		"abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyz then words after it",
		"keep " + band.Render("this band of words with its spaces") + " and the rest after it",
		"trailing spaces at the end of a long row of words stay where they fit      ",
	}
	for _, row := range rows {
		for _, w := range []int{12, 17, 24, 31, 40, 52} {
			if cells(row) <= w {
				continue
			}
			var want []string
			for _, l := range strings.Split(lipgloss.NewStyle().Width(w).Render(row), "\n") {
				want = append(want, strings.TrimRight(ansi.Strip(l), " "))
			}
			var got []string
			for _, l := range boxWrap(row, w) {
				if cells(l) > w {
					t.Errorf("%q at %d: a row of %d cells: %q", ansi.Strip(row), w, cells(l), ansi.Strip(l))
				}
				got = append(got, strings.TrimRight(ansi.Strip(l), " "))
			}
			if strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("%q at %d:\n got  %q\n want %q", ansi.Strip(row), w, got, want)
			}
		}
	}

	styled := boxWrap(bold.Render("one two three four"), 13)
	if len(styled) != 2 || !strings.HasSuffix(styled[0], "\x1b[0m") || styled[1] != "\x1b[1mfour\x1b[0m" {
		t.Errorf("a style over a break: %q", styled)
	}
}
