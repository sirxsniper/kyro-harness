package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Clusters that terminals counting character by character draw wider than
// a measure of whole clusters does: a skin tone, a flag and a joined emoji
// with VS16 on a later character.
const (
	thumbs   = "👍🏽"
	flagGB   = "🇬🇧"
	zombieM  = "🧟‍♂️"
	clusters = "thumbs up " + thumbs + ", the flag " + flagGB + " and the zombie " + zombieM
)

// Every box at the bottom keeps its right border in column w-2 when its
// rows hold a skin tone, a flag or a joined emoji, in a terminal that
// counts character by character (macOS Terminal, iTerm2) and in one that
// draws a cluster whole: the input, the permission box and the box inside
// it, the question with its choices and a typed answer, the picker, the
// pinned panel and a settings field. What was typed is wrapped, not cut.
func TestBoxesEndOnTheirBorderWithWideClusters(t *testing.T) {
	for _, c := range []struct {
		w, h    int
		compose bool
	}{{80, 30, false}, {80, 30, true}, {203, 52, false}, {203, 52, true}, {160, 45, false}} {
		d := newDriftRun(t, c.w, c.h, c.compose, false)
		m := d.m
		m.running, m.agentTurn, m.started, m.turnStart = true, true, time.Now(), time.Now()
		m.setMode(permission.Full)
		show := func(step string) string {
			t.Helper()
			d.step = step
			m.dirty()
			d.frame()
			return strings.Join(d.vt.screen()[c.h-m.fv.footRows:], "\n")
		}
		has := func(step, screen string, want ...string) {
			t.Helper()
			for _, s := range want {
				if !strings.Contains(screen, s) {
					t.Errorf("%dx%d (compose %v) %s: %q is not on the screen:\n%s", c.w, c.h, c.compose, step, s, screen)
				}
			}
		}

		m.ta.SetValue("Input " + clusters)
		m.fitInput()
		has("the input", show("the input"), thumbs, flagGB, zombieM)
		m.ta.SetValue(strings.Repeat(thumbs, 60))
		m.fitInput()
		if got := thumbsShown(show("sixty thumbs typed")); got != 60 {
			t.Errorf("%dx%d (compose %v): %d of the 60 thumbs typed show", c.w, c.h, c.compose, got)
		}
		m.ta.SetValue("")
		m.fitInput()

		askPerm(m, shellReq("echo "+clusters+" done"))
		has("the permission box", show("the permission box"), thumbs, flagGB, zombieM)
		m.perm = nil

		m.Update(askMsg{q: tools.Question{Text: "Which one? " + clusters, Header: "Choice",
			Options: []string{"the " + flagGB + " one", "the " + zombieM + " one", thumbs},
			Details: []string{"with " + clusters, "", ""}, Recommended: 0}, reply: make(chan string, 1)})
		has("the question", show("the question"), thumbs, flagGB, zombieM)
		m.ask.typing = true
		m.ask.field.SetValue("mine: " + zombieM + flagGB + thumbs)
		has("a typed answer", show("a typed answer"), "mine:")
		m.ask = nil

		m.pick = &picker{title: "Pick " + clusters, items: []pickItem{
			{Label: "the " + flagGB + " one", Detail: "with " + clusters},
			{Label: "the " + zombieM + " one " + thumbs, Detail: thumbs + flagGB},
		}}
		has("the picker", show("the picker"), flagGB, zombieM)
		m.pick = nil

		m.input = &inputState{label: "Name " + clusters, hint: "hint " + clusters, text: zombieM + flagGB + thumbs}
		has("a settings field", show("a settings field"), thumbs, flagGB, zombieM)
		m.input = nil

		m.a.State().Todos = []tools.Todo{{Content: "Task " + clusters, Status: "in_progress", Started: time.Now()}, {Content: "Next " + zombieM, Status: "pending"}}
		m.panelAt = time.Time{}
		screen := show("the pinned tasks")
		if m.sideW() == 0 {
			has("the pinned tasks", screen, zombieM)
		}
		m.a.State().Todos = nil

		if len(d.found) > 0 {
			t.Errorf("%dx%d (compose %v), %d frames:%s", c.w, c.h, c.compose, d.frames, d.report())
		}
	}
}

// thumbsShown is how many thumbs with their skin tone s shows. The
// textarea breaks a word longer than its row between characters, by its
// own measure, so one thumb can have its tone at the start of the next row:
// the thumbs and the tones are counted apart.
func thumbsShown(s string) int {
	return min(strings.Count(s, "👍"), strings.Count(s, "🏽"))
}

// edgesOK reports what is wrong with a box drawn w-1 cells wide: a row of
// another width by the screen's measure, or one that does not end on the
// right border.
func edgesOK(box string, w int) string {
	for i, row := range strings.Split(box, "\n") {
		plain := ansi.Strip(row)
		if got := cells(row); got != w {
			return fmt.Sprintf("row %d is %d cells, not %d: %q", i, got, w, plain)
		}
		if !strings.HasSuffix(plain, "│") && !strings.HasSuffix(plain, "╮") && !strings.HasSuffix(plain, "╯") {
			return fmt.Sprintf("row %d does not end on the border: %q", i, plain)
		}
	}
	return ""
}

// The pinned panel and the boxes printed in the conversation are as wide
// as they are meant to be by the screen's measure, every row ending on the
// border, whatever their rows hold.
func TestPrintedBoxesKeepTheirWidth(t *testing.T) {
	for _, w := range []int{80, 203} {
		lines := []string{"Task " + clusters, strings.Repeat(zombieM, w/4) + " overflowing", "plain"}
		if off := edgesOK(panel(lines, w), w-1); off != "" {
			t.Errorf("%d wide, the panel: %s", w, off)
		}
		body := "Servers\n\n● " + clusters + "\n  " + strings.Repeat(thumbs+" ", w/3)
		if off := edgesOK(boxLook{border: cLine, width: w - 4, padX: 2, padY: 1}.draw(body), w-2); off != "" {
			t.Errorf("%d wide, a printed box: %s", w, off)
		}
		var bp bypassExtra
		if off := edgesOK(boxLook{border: cLine, width: w - 4, padX: 2, padY: 1, flow: &flowPaint{pal: bp.palette(), phase: 7}}.draw(body), w-2); off != "" {
			t.Errorf("%d wide, the message box in Bypass: %s", w, off)
		}
		// A document shown before a question has its bar down the left
		// and nothing padding its rows past the room it was laid out in.
		plan := "- step one " + clusters + "\n- " + strings.Repeat(thumbs+" ", w/3) + "\n- " + strings.Repeat("plain words ", w/6)
		for i, row := range strings.Split(renderShown("Plan", plan, w, false), "\n") {
			if got := cells(row); got > w-2 {
				t.Errorf("%d wide, the plan's row %d is %d cells: %q", w, i, got, ansi.Strip(row))
			}
			if !strings.HasPrefix(ansi.Strip(row), "┃ ") {
				t.Errorf("%d wide, the plan's row %d has no bar: %q", w, i, ansi.Strip(row))
			}
		}
	}
}

// A box draws its rows to its width by the screen's measure: a row that
// fits is padded, a longer one wrapped, tabs widened. Where its column is
// known, a row terminals draw at different widths moves to the right
// border's column before drawing it; a row every terminal draws alike
// does not, and neither does a box whose column is not known.
func TestBoxLook(t *testing.T) {
	bx := boxLook{border: cLine, width: 20, padX: 2, padY: 1, margin: 1}
	box := bx.draw("a\tb\n" + thumbs + flagGB + "\nthe words of a row that is too long")
	want := []string{
		" ╭────────────────────╮",
		" │                    │",
		" │  a    b            │",
		" │  " + thumbs + flagGB + "          │",
		" │  the words of a    │",
		" │  row that is too   │",
		" │  long              │",
		" │                    │",
		" ╰────────────────────╯",
	}
	if got := strings.Split(ansi.Strip(box), "\n"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if columnMove.MatchString(box) {
		t.Errorf("a box whose column is not known moves the cursor: %q", box)
	}
	bx.from = 3
	rows := strings.Split(bx.draw("plain\n"+thumbs), "\n")
	if columnMove.MatchString(rows[2]) {
		t.Errorf("a row every terminal draws alike moves the cursor: %q", rows[2])
	}
	// From column 3, after a space of margin and the border, 20 cells:
	// the right border is in column 25.
	if want := ansi.CursorHorizontalAbsolute(25) + "│"; !strings.HasSuffix(rows[3], want) {
		t.Errorf("a row drawn at different widths ends %q, want it to end %q", rows[3], want)
	}
	if got := cells(rows[3]); got != 1+1+20+1 {
		t.Errorf("the row is %d cells", got)
	}
}

var columnMove = regexp.MustCompile(`\x1b\[\d*G`)

// The box's border keeps the colour lipgloss gave it.
func TestBoxLookBorderColour(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	box := boxLook{border: cWarn, width: 6}.draw("hi")
	edge := lipgloss.NewStyle().Foreground(cWarn)
	want := edge.Render("╭──────╮") + "\n" + edge.Render("│") + "hi    " + edge.Render("│") + "\n" + edge.Render("╰──────╯")
	if box != want {
		t.Errorf("got %q, want %q", box, want)
	}
}

// What was typed in the input is wrapped by the screen's measure where the
// textarea's own measure put more on a row than fits, never cut; rows that
// fit stay as they are.
func TestTextRowsIn(t *testing.T) {
	view := "short   \n" + strings.Repeat(thumbs, 10) + "    "
	rows := strings.Split(textRowsIn(view, "", 12), "\n")
	if rows[0] != "short   " {
		t.Errorf("a row that fits changed: %q", rows[0])
	}
	if got := strings.Count(strings.Join(rows, ""), thumbs); got != 10 {
		t.Errorf("%d of 10 thumbs kept: %q", got, rows)
	}
	for _, r := range rows {
		if cells(r) > 12 {
			t.Errorf("a row of %d cells: %q", cells(r), r)
		}
	}
}

// The input box at 80 columns with sixty thumbs typed shows them all, every
// row of the box ending on its border.
func TestInputBoxWrapsWideClusters(t *testing.T) {
	m := fullModel(t, 80, 30)
	m.ta.SetValue(strings.Repeat(thumbs, 60))
	m.fitInput()
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	var box []string
	for _, row := range strings.Split(m.bottomArea(), "\n") {
		if p := ansi.Strip(row); strings.HasPrefix(p, " ╭") || strings.HasPrefix(p, " │") || strings.HasPrefix(p, " ╰") {
			box = append(box, row)
		}
	}
	if off := edgesOK(strings.Join(box, "\n"), 79); off != "" {
		t.Fatal(off)
	}
	if got := thumbsShown(strings.Join(box, "")); got != 60 {
		t.Errorf("%d of the 60 thumbs show:\n%s", got, ansi.Strip(strings.Join(box, "\n")))
	}
}

// A row ending in a prepended concatenation mark is even by itself, but the
// mark joins the space after it into one cluster, which a terminal that
// draws a cluster as one character draws a cell narrower. Every box keeps
// its right border, and the rule between the conversation and the sidebar
// its column, on a row ending in one: in the input, the permission box, the
// question and the conversation.
func TestMarksJoiningThePaddingKeepTheBorders(t *testing.T) {
	for _, text := range []string{"Total ؀", "See ayah ۝", "Syriac ܏", "Kaithi \U000110bd"} {
		if lo, hi := tea.CellRange(text); lo != hi || !tea.JoinsNext(text) {
			t.Fatalf("setup: %q measures %d..%d by itself and joins what follows %v", text, lo, hi, tea.JoinsNext(text))
		}
		for _, c := range []struct {
			w, h    int
			compose bool
		}{{80, 30, true}, {80, 30, false}, {160, 45, true}, {203, 52, true}, {203, 52, false}} {
			d := newDriftRun(t, c.w, c.h, c.compose, false)
			m := d.m
			m.setMode(permission.Ask)
			m.ta.SetValue(text + "\nand a second row, where the cursor is")
			m.fitInput()
			d.step = "the input"
			d.frame()
			m.ta.SetValue("")
			m.fitInput()

			askPerm(m, shellReq("echo "+text))
			d.step = "the permission box"
			d.frame()
			m.perm = nil

			m.Update(askMsg{q: tools.Question{Text: "Which one? " + text, Options: []string{text, "the other"}, Recommended: 0}, reply: make(chan string, 1)})
			d.step = "the question"
			d.frame()
			m.ask = nil

			m.emit(static("  " + text))
			d.step = "the conversation"
			d.frame()
			if cw := m.contentWidth(); m.sideW() > 0 {
				for y, row := range d.vt.grid {
					if !strings.Contains(d.vt.screen()[y], text[:5]) {
						continue
					}
					if got := row[cw+1].s; got != "│" && got != "┃" {
						d.note("the rule beside the conversation moved", fmt.Sprintf("%dx%d row %d: column %d holds %q", c.w, c.h, y, cw+1, got))
					}
				}
			}
			if len(d.found) > 0 {
				t.Errorf("%q at %dx%d (compose %v):%s", text, c.w, c.h, c.compose, d.report())
			}
		}
	}
}
