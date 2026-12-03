package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/commands"
)

// A mark ended by the 8-bit string terminator written as a character
// (U+009C) ends where it was measured to end in a terminal that ends a
// string only with BEL or ESC \ (the model's terminal): the text after it
// and the rows below it are drawn, where they went into the mark and the
// last frame's input box and status bar stayed on screen.
func TestMarkEndedByC1TerminatorKeepsTheFrame(t *testing.T) {
	for _, end := range []string{"\x1b\\", "\u009c"} {
		vt := newVT(40, 5)
		f := tea.NewFrames(vt, 40, 5)
		f.Draw("old 1\nold 2\nold 3\n╭ old input ╮\nold status")
		f.Draw("header\nconversation\nsee \x1b]8;;mailto:a@b" + end + "docs\x1b]8;;" + end + " here\n╭ input ╮\nstatus bar")
		want := []string{"header", "conversation", "see docs here", "╭ input ╮", "status bar"}
		for i, g := range vt.screen() {
			if strings.TrimRight(g, " ") != want[i] {
				t.Errorf("end %+q: row %d shows %q, want %q", end, i, strings.TrimRight(g, " "), want[i])
			}
		}
	}
}

// Names and descriptions from the project are made safe to draw wherever
// the screen lists them: a file's name in the @ list, a command's
// description and usage in the / menu, a picker's labels and details. An
// escape sequence in them would erase or restyle their row, and a mark
// ended by U+009C would take the rows after it.
func TestProjectTextDrawnSafely(t *testing.T) {
	for _, sz := range [][2]int{{203, 52}, {120, 40}, {80, 24}} {
		d := newDriftRun(t, sz[0], sz[1], false, false)
		m := d.m
		root := t.TempDir()
		m.o.Root = root
		for _, name := range []string{"draft \x1b[2K\x1b[7mnotes.md", "notes \x1b]8;;mailto:sam@example.com\u009cplan.md"} {
			if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
				t.Skipf("this file system takes no such name: %v", err)
			}
		}
		d.frame()

		d.step = "the @ list"
		m.ta.SetValue("@")
		m.ta.CursorEnd()
		if cmd := m.refreshMention(); cmd != nil {
			if msg := cmd(); msg != nil {
				m.Update(msg)
			}
		}
		if !m.mentionShown() || len(m.mention.hits) != 2 {
			t.Fatalf("the @ list shows %q", m.mention.hits)
		}
		d.frame()
		d.frame()
		shown := ansi.Strip(strings.Join(d.vt.screen(), "\n"))
		if !strings.Contains(shown, "@draft notes.md") || !strings.Contains(shown, "@notes plan.md") {
			t.Errorf("%dx%d: the @ list does not show both names:\n%s", sz[0], sz[1], shown)
		}

		d.step = "the / menu"
		c := commands.Parse("aaship", "---\ndescription: Ship it \x1b[2K\x1b]8;;mailto:a@b\u009cnow\nusage: \x1b[7m<version>\n---\nDo the release.")
		c.Source = "project"
		m.o.Commands["aaship"] = c
		m.ta.SetValue("/aa")
		m.ta.CursorEnd()
		m.refreshMention()
		if m.mentionShown() {
			t.Fatal("the @ list is still shown")
		}
		d.frame()
		d.frame()
		shown = strings.Join(d.vt.screen(), "\n")
		if !strings.Contains(shown, "Ship it now") || !strings.Contains(shown, "/aaship <version>") {
			t.Errorf("%dx%d: the / menu does not show the command's description and usage:\n%s", sz[0], sz[1], shown)
		}

		d.step = "a picker"
		m.ta.SetValue("")
		m.pick = &picker{title: "Open \x1b[2Ka session", items: []pickItem{
			{Label: "one \x1b[2K\x1b[7mtwo", Detail: "saved \x1b]8;;x\u009cyesterday"},
			{Label: "three", Detail: "four"},
		}}
		d.frame()
		d.frame()
		shown = strings.Join(d.vt.screen(), "\n")
		if !strings.Contains(shown, "Open a session") || !strings.Contains(shown, "one two") || !strings.Contains(shown, "saved yesterday") {
			t.Errorf("%dx%d: the picker does not show its title, label and detail:\n%s", sz[0], sz[1], shown)
		}
		m.pick = nil
		d.frame()

		if len(d.found) > 0 {
			t.Errorf("%dx%d:%s", sz[0], sz[1], d.report())
		}
	}
}
