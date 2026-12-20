package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// TestRecordLogoFrames writes the logo's frames over time as the screen
// draws them, each 100 ms frame as ANSI (<scene>/NNNN.ans) and as text
// (NNNN.txt), for pictures and animations of it: the full window's opening,
// a working period, the done wave, the inline screen's opening and the work
// view's head, and the model picker at 80 and 160 columns. It runs only
// with KYRO_RECORD_LOGO set to the folder to write to.
func TestRecordLogoFrames(t *testing.T) {
	dir := os.Getenv("KYRO_RECORD_LOGO")
	if dir == "" {
		t.Skip("KYRO_RECORD_LOGO is not set")
	}
	colourful(t)
	withOpening(t)
	setHome(t, "/home/sam")
	write := func(scene string, n int, frame string, h int) {
		t.Helper()
		frame = expandFill(frame, h)
		d := filepath.Join(dir, scene)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		name := filepath.Join(d, fmt.Sprintf("%04d", n))
		os.WriteFile(name+".ans", []byte(frame), 0o644)
		os.WriteFile(name+".txt", []byte(ansi.Strip(frame)), 0o644)
	}
	still := func(m *model) {
		m.hw = hwInfo{Host: "box", OS: "Linux", CPU: "AMD Ryzen 9 7950X", Threads: 32, CPUPct: 23, MemUsed: 14 << 30, MemTotal: 64 << 30, GPU: "RTX 4090", GPUMemUsed: 3 << 30, GPUMemTotal: 24 << 30, GPUPct: 7}
		m.o.Version = "v0.1.67"
		m.o.Root = "/home/sam/code/notes"
	}

	// The full window: the opening, a working period and the done wave.
	clock := &fakeClock{at: time.Now()}
	base := clock.at
	m := rowsScreen(t, 160, 36)
	m.full, m.fv.follow = true, true
	still(m)
	m.logo.clock = clock.now
	m.logo.opened = base
	for at := 0; at <= logoIntro; at += 100 {
		clock.set(base, at)
		m.fv.headAt = time.Time{}
		write("intro", at/100, m.View(), 36)
	}
	m.logo.opened = time.Time{}
	m.running, m.agentTurn, m.turnStart = true, true, base
	for at := 0; at <= logoPeriod; at += 100 {
		clock.set(base, at)
		m.fv.headAt = time.Time{}
		write("working", at/100, m.View(), 36)
	}
	m.running, m.agentTurn = false, false
	m.logo.done = base.Add(logoPeriod * time.Millisecond)
	for at := 0; at <= logoDoneFor; at += 100 {
		clock.set(m.logo.done, at)
		m.fv.headAt = time.Time{}
		write("done", at/100, m.View(), 36)
	}

	// The inline screen's opening, at the top of its live area.
	clock.at = base
	in := inlineModel(t, clock, "")
	still(in)
	in.a.SetModel(m.a.Model()) // Velo on the console, as above
	in.Update(teaSize(100, 30))
	for at := 0; at <= logoIntro; at += 100 {
		clock.set(base, at)
		write("inline", at/100, in.View(), 30)
	}

	// The work view's head while a turn runs, and its wave.
	w := rowsScreen(t, 120, 34)
	w.full = true
	still(w)
	w.work = &workView{}
	w.logo.clock, w.logo.opened = clock.now, time.Time{}
	w.running, w.agentTurn, w.turnStart = true, true, base
	for at := 0; at <= logoWorkFor; at += 100 {
		clock.set(base, at)
		write("work", at/100, w.viewWork(), 34)
	}

	// The model picker, at 80 and 160 columns, the start screen settled.
	openingPlays = false
	// The full window (the default), then the classic screen with the
	// header it printed above the view.
	for _, sz := range [][2]int{{80, 24}, {160, 45}} {
		for _, full := range []bool{true, false} {
			p := rowsScreen(t, sz[0], sz[1])
			scene := fmt.Sprintf("picker%d", sz[0])
			if full {
				p.full, p.fv.follow = true, true
			} else {
				scene = fmt.Sprintf("classic%d", sz[0])
			}
			still(p)
			p.Update(p.cmdModel("")())
			frame := func() string {
				if full {
					p.fv.headAt = time.Time{}
					return p.View()
				}
				return strings.TrimSuffix(p.header(sz[0]), "\n") + "\n" + p.View()
			}
			write(scene, 0, frame(), sz[1])
			p.Update(tea.KeyMsg{Type: tea.KeyDown})
			p.Update(tea.KeyMsg{Type: tea.KeyDown})
			write(scene, 1, frame(), sz[1])
		}
	}
}

// expandFill is a classic screen's view as the renderer lays it out in a
// window h rows tall: blank rows where it marks its fill point, and its last
// h rows when it is taller.
func expandFill(view string, h int) string {
	if !strings.Contains(view, tea.FillPoint) {
		return view
	}
	rows := strings.Split(view, "\n")
	n := 0
	for _, r := range rows {
		if r != tea.FillPoint {
			n++
		}
	}
	var out []string
	for _, r := range rows {
		if r == tea.FillPoint {
			for i := 0; i < h-n; i++ {
				out = append(out, "")
			}
			continue
		}
		out = append(out, r)
	}
	if len(out) > h {
		out = out[len(out)-h:]
	}
	return strings.Join(out, "\n")
}
