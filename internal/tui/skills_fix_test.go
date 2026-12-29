package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// collectionDir is a folder of three skills, docx, pptx and xlsx.
func collectionDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range []string{"docx", "pptx", "xlsx"} {
		writeSkill(t, filepath.Join(dir, "skills"), n, "description: Make and edit "+n+" files.\n", "Use it.")
	}
	return dir
}

// drive runs cmd as the program does, answering each question box with
// answer (typed when it is not one of the options) and handing the pick
// list to atPick once; it fails when cmd has not ended within the time.
func (ss *skillScreen) drive(t *testing.T, cmd tea.Cmd, answer func(q string) string, atPick func(m *model)) {
	t.Helper()
	m := ss.m
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	deadline := time.After(10 * time.Second)
	picked := false
	for {
		select {
		case msg := <-ss.b.q:
			ss.update(t, msg)
		case msg := <-done:
			ss.update(t, msg)
			for {
				select {
				case msg := <-ss.b.q:
					ss.update(t, msg)
				default:
					return
				}
			}
		case <-deadline:
			t.Fatalf("the install did not end (busy %v); said %q", m.skillBusy, strings.Join(printedText(m), " / "))
		}
		if a := m.ask; a != nil {
			m.answerAsk(answer(a.q.Text))
		}
		if p := m.pick; p != nil && !picked && strings.Contains(p.title, "space or enter ticks one") && atPick != nil {
			picked = true
			atPick(m)
		}
	}
}

// leftovers are the quarantine folders an install left in the plugins
// folder.
func leftovers() []string {
	var out []string
	entries, _ := os.ReadDir(config.PluginsDir())
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".add-") {
			out = append(out, e.Name())
		}
	}
	return out
}

// The engine's pick list closed some other way than its own rows (from Kyro
// Desktop's window or the console, or another list opened in its place)
// ends the install with nothing installed: no install stays under way, no
// quarantine folder stays, and the next /skills add runs.
func TestSkillsPickListClosedElsewhere(t *testing.T) {
	for _, tc := range []struct {
		name  string
		close func(m *model)
	}{
		{"dismissed in the window", func(m *model) {
			cur, _ := m.visiblePrompt()
			m.rc.ask.shown, m.rc.ask.id = cur, "pr1"
			res := &rcResult{desk: true}
			if cmd := m.rcAnswer(rcCmdMsg{Type: "answer", RequestID: "pr1", Dismiss: true}, res); cmd != nil {
				cmd()
			}
			if res.refused || m.pick != nil {
				m.pick = nil
			}
		}},
		{"another list in its place", func(m *model) {
			m.Update(funcMsg(func(m *model) tea.Cmd {
				m.pick = &picker{title: "Pick a model", items: []pickItem{{Label: "one", Value: 1}}}
				return nil
			}))
			m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ss := newSkillScreen(t)
			m := ss.m
			dir := collectionDir(t)
			ss.drive(t, m.cmdSkills("add "+dir), func(string) string { return "Choose" }, tc.close)
			if m.skillBusy || !strings.Contains(lastSaid(m), "Nothing was installed.") {
				t.Fatalf("busy %v, said %q", m.skillBusy, lastSaid(m))
			}
			if l := leftovers(); len(l) > 0 {
				t.Fatalf("left %v", l)
			}
			ss.drive(t, m.cmdSkills("add "+dir), func(q string) string {
				if strings.Contains(q, "Install which?") {
					return "All 3"
				}
				return "Install"
			}, nil)
			if strings.Contains(strings.Join(printedText(m), "\n"), "under way already") {
				t.Fatalf("the next install was refused: %q", lastSaid(m))
			}
			if got := strings.Join(installedSkills(), ","); got != "docx,pptx,xlsx" {
				t.Fatalf("the next install installed %q; said %q", got, lastSaid(m))
			}
		})
	}
}

// installedSkills are the skills of every bundle in the plugins folder.
func installedSkills() []string {
	var got []string
	entries, _ := os.ReadDir(config.PluginsDir())
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		skills, _ := os.ReadDir(filepath.Join(config.PluginsDir(), e.Name(), "skills"))
		for _, sk := range skills {
			got = append(got, sk.Name())
		}
	}
	return got
}

// A typed answer in the screen's install questions is never thrown away:
// at a collection's "which?", the names typed for Only some are what is
// installed (no pick list); at any other question, a choice typed by its
// words or number is taken, and anything else asks again.
func TestSkillsTypedAnswers(t *testing.T) {
	t.Run("names at which", func(t *testing.T) {
		ss := newSkillScreen(t)
		m := ss.m
		var asked []string
		ss.drive(t, m.cmdSkills("add "+collectionDir(t)), func(q string) string {
			asked = append(asked, q+" ["+strings.Join(m.ask.q.Options, "/")+" + "+m.ask.q.Other+"]")
			return "pptx"
		}, func(m *model) { t.Fatal("the pick list opened after the names were typed") })
		if got := strings.Join(installedSkills(), ","); got != "pptx" {
			t.Fatalf("installed %q; asked %q; said %q", got, asked, lastSaid(m))
		}
		if len(asked) != 1 || !strings.Contains(asked[0], "+ Only some]") {
			t.Fatalf("asked %q", asked)
		}
	})
	t.Run("a choice typed", func(t *testing.T) {
		ss := newSkillScreen(t)
		m := ss.m
		src := filepath.Join(t.TempDir(), "pdf")
		writeSkill(t, filepath.Dir(src), "pdf", "description: Read and fill PDF forms.\n", "Use it.")
		var asked []string
		typed := []string{"yes please", "1"}
		ss.drive(t, m.cmdSkills("add "+src), func(q string) string {
			asked = append(asked, q)
			a := typed[0]
			typed = typed[1:]
			return a
		}, nil)
		if len(asked) != 2 || !strings.HasPrefix(asked[1], "“yes please” is not one of the choices.") {
			t.Fatalf("asked %q", asked)
		}
		if got := strings.Join(installedSkills(), ","); got != "pdf" {
			t.Fatalf("installed %q; said %q", got, lastSaid(m))
		}
	})
}
