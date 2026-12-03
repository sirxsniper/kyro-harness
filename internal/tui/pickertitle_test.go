package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// styleBefore is the last colour or style set before the first sight of
// text in s, the sequences that set it run together.
func styleBefore(s, text string) string {
	i := strings.Index(s, text)
	if i < 0 {
		return ""
	}
	s = s[:i]
	end := len(s)
	for end > 0 && s[end-1] == 'm' {
		j := strings.LastIndex(s[:end], "\x1b[")
		if j < 0 || !colourSequence(s[j:end]) {
			break
		}
		end = j
	}
	return s[end:]
}

// opening is the sequence a style starts its text with.
func opening(st lipgloss.Style) string {
	before, _, _ := strings.Cut(st.Render("x"), "x")
	return before
}

// The trust question keeps Kyro's colours: the folder dim, and the warning
// for the home folder or the top of the disk amber, so it stands out from
// the question. A folder whose name holds escape sequences is drawn
// without them.
func TestTrustQuestionKeepsItsColours(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	home := "/home/sam" // short enough for one row at 80 columns
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, w := range []int{203, 160, 80} {
		m := memoryModel(t)
		m.Update(teaSize(w, 52))
		m.o.Root = home
		m.pick = m.trustPicker()
		v := m.viewPicker()
		if got, want := styleBefore(v, home), opening(sDim); !strings.Contains(got, want) {
			t.Errorf("%d: the folder is drawn with %q, not dim (%q)", w, got, want)
		}
		if got, want := styleBefore(v, "! This is your home folder"), opening(sWarn); !strings.Contains(got, want) {
			t.Errorf("%d: the warning is drawn with %q, not amber (%q)", w, got, want)
		}
	}

	m := memoryModel(t)
	m.Update(teaSize(160, 45))
	m.o.Root = "/work/\x1b[2Kgame\x1b]8;;https://example.com/ and\u0085 more"
	m.pick = m.trustPicker()
	v := m.viewPicker()
	for _, l := range strings.Split(v, "\n") {
		if kind, what := strayIn(l); kind != "" {
			t.Errorf("a row of the question carries %s %s: %q", kind, what, ansi.Strip(l))
		}
	}
	shown := drawableLine(m.o.Root)
	if got := styleBefore(v, shown); shown == m.o.Root || !strings.Contains(got, opening(sDim)) {
		t.Errorf("the folder made safe to draw (%q) is drawn with %q, not dim:\n%s", shown, got, ansi.Strip(v))
	}
}

// Kyro's colours stay in a styled text and nothing else that moves the
// cursor, erases or opens a link does.
func TestDrawableStyledKeepsColoursOnly(t *testing.T) {
	in := "\x1b[1mtitle\x1b[0m \x1b[38;2;1;2;3mdim\x1b[0m\x1b[2K\x1b[1G\x1b]8;;u\aend\tx\r\u0085y"
	want := "\x1b[1mtitle\x1b[0m \x1b[38;2;1;2;3mdim\x1b[0mend    xy"
	if got := drawableStyled(in); got != want {
		t.Fatalf("drawableStyled(%q) = %q, want %q", in, got, want)
	}
	if got := drawableStyled("plain"); got != "plain" {
		t.Fatalf("plain text changed: %q", got)
	}
}
