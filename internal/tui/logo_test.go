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

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

var logoStates = []struct {
	name string
	s    logoState
}{{"start", logoStart}, {"idle", logoIdle}, {"working", logoWorking}, {"done", logoDone}}

// logoTestTimes is every frame from 0 to 10 s, and times between frames.
func logoTestTimes() []int {
	var ts []int
	for t := 0; t <= 10000; t += 100 {
		ts = append(ts, t)
	}
	return append(ts, 1, 37, 99, 150, 777, 1234, 2299, 4799, 9601)
}

func logoText(s logoState, t int) string { return ansi.Strip(strings.Join(logoRows(s, t), "\n")) }

// The still logo is these characters, and Banner shows it.
func TestLogoIdleFrame(t *testing.T) {
	want := []string{
		"██ ▗█▛  ▜█▖▗█▛  ██▀▀█▙  ▟█▀▀█▙",
		"████▌    ▀██▀   ██▄▄█▛  ██  ██",
		"██ ▝█▙    ██    ██ ▝█▙  ▜█▄▄█▛",
	}
	for i, row := range Logo() {
		if got := ansi.Strip(row); got != want[i] {
			t.Errorf("row %d: %q, want %q", i+1, got, want[i])
		}
	}
	// The printed banner has the CODE chip after KYRO's first row, the
	// other rows padded to the same width.
	chip := []string{"  CODE ", strings.Repeat(" ", logoChipWidth), strings.Repeat(" ", logoChipWidth)}
	banner := strings.Split(ansi.Strip(Banner([]string{"Kyro Code", "a model", "~/code"}, 100)), "\n")
	for i, row := range banner {
		if !strings.HasPrefix(row, "  "+want[i]+chip[i]+"    ") {
			t.Errorf("banner row %d: %q", i+1, row)
		}
	}
}

// Every frame of every state is 30 cells wide and 3 rows tall, and the
// one-line form 4 cells wide.
func TestLogoSizeInEveryFrame(t *testing.T) {
	for _, st := range logoStates {
		for _, tt := range logoTestTimes() {
			rows := logoRows(st.s, tt)
			if len(rows) != 3 {
				t.Fatalf("%s at %d ms: %d rows", st.name, tt, len(rows))
			}
			for i, row := range rows {
				if w := ansi.StringWidth(row); w != logoWidth || cellWidth(row) != logoWidth {
					t.Fatalf("%s at %d ms: row %d is %d wide: %q", st.name, tt, i+1, w, ansi.Strip(row))
				}
			}
			if w := ansi.StringWidth(logoLine(st.s, tt)); w != 4 {
				t.Fatalf("%s at %d ms: the one-line form is %d wide", st.name, tt, w)
			}
		}
	}
}

// Start is the still logo from 2.3 s, done from 0.8 s, and working in its
// rest between bands; every frame before that moves.
func TestLogoSettles(t *testing.T) {
	idle := logoCells(logoIdle, 0)
	for _, tt := range logoTestTimes() {
		frame := tt%100 == 0
		if logoCells(logoIdle, tt) != idle {
			t.Fatalf("idle moves at %d ms", tt)
		}
		switch still := logoCells(logoStart, tt) == idle; {
		case tt >= logoIntro && !still:
			t.Errorf("start moves at %d ms", tt)
		case frame && tt < 2200 && still:
			t.Errorf("start is still at %d ms", tt)
		}
		switch still := logoCells(logoDone, tt) == idle; {
		case tt >= logoDoneFor && !still:
			t.Errorf("done moves at %d ms", tt)
		case frame && tt < logoDoneFor && still:
			t.Errorf("done is still at %d ms", tt)
		}
		switch ph, still := tt%logoPeriod, logoCells(logoWorking, tt) == idle; {
		case ph >= logoBandFor && !still:
			t.Errorf("working moves in its rest at %d ms", tt)
		case frame && ph >= 100 && ph <= 2000 && still:
			t.Errorf("working has no band at %d ms", tt)
		}
	}
	// The intro begins with nothing but dust; the wave and the band light
	// cells without changing their glyphs.
	if txt := logoText(logoStart, 0); strings.ContainsAny(txt, "▗▖▄▝▐▞▟▘▚▌▙▀▜▛█") {
		t.Errorf("the intro starts solid:\n%s", txt)
	}
	if logoText(logoWorking, 1000) != logoText(logoIdle, 0) {
		t.Error("the band changes the letters")
	}
	if !strings.ContainsFunc(logoText(logoDone, 200), func(r rune) bool { return r > 0x2800 && r <= 0x28FF }) {
		t.Error("the done wave turns no cell to dots")
	}
}

// The same state and t always draw the same frame.
func TestLogoSameForSameT(t *testing.T) {
	for _, st := range logoStates {
		for _, tt := range logoTestTimes() {
			a, b := logoRows(st.s, tt), logoRows(st.s, tt)
			if strings.Join(a, "\n") != strings.Join(b, "\n") || logoLine(st.s, tt) != logoLine(st.s, tt) {
				t.Fatalf("%s at %d ms draws two frames", st.name, tt)
			}
		}
	}
	if logoText(logoStart, 1000) == logoText(logoStart, 1100) {
		t.Error("the dust does not move from one frame to the next")
	}
}

// The gradient runs from the accent colour at the top left to cyan at the
// bottom right, on a slant.
func TestLogoGradient(t *testing.T) {
	useKyro(t)
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
	})
	cells := logoCells(logoIdle, 0)
	if c := cells[0][0].tone; c.from != &cAccent || c.to != &cCyan || c.k != 0 {
		t.Errorf("top left: %+v", c)
	}
	if c := cells[2][29].tone; c.k != 1 {
		t.Errorf("bottom right: %+v", c)
	}
	if a, b := cells[0][10].tone.k, cells[2][10].tone.k; b <= a {
		t.Errorf("no slant: %v above %v", a, b)
	}
	rows := Logo()
	if !hasRGB(rows[0], "#7FA5FF") || !hasRGB(rows[2], "#5ED3E0") {
		t.Errorf("the ends: %q", rows)
	}
	line := logoLine(logoIdle, 0)
	if ansi.Strip(line) != "KYRO" || !hasRGB(line, "#7FA5FF") || !hasRGB(line, "#5ED3E0") || !strings.Contains(line, "1;") {
		t.Errorf("the one-line form: %q", line)
	}
}

var reColourCodes = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// sgrs is every set of colour codes s turns on.
func sgrs(s string) map[string]bool {
	out := map[string]bool{}
	for _, m := range reColourCodes.FindAllStringSubmatch(s, -1) {
		if m[1] != "" && m[1] != "0" {
			out[m[1]] = true
		}
	}
	return out
}

// With 16 colours the settled logo is the accent colour and cyan, and
// nothing else, on a dark terminal and on a light one.
func TestLogo16Colours(t *testing.T) {
	useKyro(t)
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
	})
	lipgloss.SetColorProfile(termenv.ANSI)
	for _, onDark := range []bool{true, false} {
		lipgloss.SetHasDarkBackground(onDark)
		buildStyles()
		code := func(c lipgloss.CompleteAdaptiveColor) string {
			for k := range sgrs(lipgloss.NewStyle().Foreground(c).Render("x")) {
				return k
			}
			return ""
		}
		accent, cyan := code(cAccent), code(cCyan)
		if accent == "" || cyan == "" || accent == cyan {
			t.Fatalf("dark %v: accent %q, cyan %q", onDark, accent, cyan)
		}
		for _, frame := range []string{strings.Join(Logo(), "\n"), strings.Join(logoRows(logoStart, 2300), "\n"), strings.Join(logoRows(logoDone, 800), "\n"), strings.Join(logoRows(logoWorking, 3000), "\n")} {
			got := sgrs(frame)
			if len(got) != 2 || !got[accent] || !got[cyan] {
				t.Errorf("dark %v: the settled logo uses %v, want only %s and %s", onDark, got, accent, cyan)
			}
		}
	}
}

// The one-line form: KYRO in bold, dust at first in the intro, and still
// once each state has settled.
func TestLogoOneLine(t *testing.T) {
	idle := logoLineCells(logoIdle, 0)
	for i, c := range idle {
		if c.ch != []rune("KYRO")[i] || !c.bold {
			t.Fatalf("letter %d: %+v", i, c)
		}
	}
	if strings.ContainsAny(ansi.Strip(logoLine(logoStart, 0)), "KYRO") {
		t.Errorf("the intro starts with letters: %q", ansi.Strip(logoLine(logoStart, 0)))
	}
	for _, tt := range logoTestTimes() {
		if got := logoLineCells(logoStart, tt) == idle; got != (tt >= 1080) {
			t.Errorf("start at %d ms: still %v", tt, got)
		}
		if got := logoLineCells(logoDone, tt) == idle; got != (tt >= 540) {
			t.Errorf("done at %d ms: still %v", tt, got)
		}
		if tt%logoPeriod >= logoBandFor && logoLineCells(logoWorking, tt) != idle {
			t.Errorf("working rests at %d ms but moves", tt)
		}
	}
	if logoLineCells(logoWorking, 1100) == idle {
		t.Error("no band in the one-line form")
	}
}

// The header has the logo in every state at the sizes it was laid out at
// before: 30 cells beside the details in a tall window, the one-line form in
// a short or narrow one, and no header in a very short one. The folder is a
// fixed one: which parts fit beside it depends on its length, and the
// project of fullModel is in the machine's temp folder.
func TestLogoHeaderSizes(t *testing.T) {
	idle := ansi.Strip(Logo()[0])
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	states := map[string]logoState{"idle": logoIdle, "start": logoStart, "working": logoWorking, "done": logoDone}
	for _, sz := range []struct {
		w, h int
		form string
	}{
		{120, 40, "tall"}, {200, 60, "tall"}, {160, 45, "tall"}, {118, 30, "tall"}, {300, 80, "tall"},
		{80, 24, "line"}, {60, 15, "line"}, {100, 18, "line"}, {100, 8, "none"},
		{40, 10, "fits"}, // the one-line form, or none while the working line takes its row
	} {
		for name, want := range states {
			for _, at := range []time.Duration{0, 450 * time.Millisecond, 1200 * time.Millisecond} {
				m := fullModel(t, sz.w, sz.h)
				m.o.Root = "/home/sam/code/notes"
				m.fv.headAt = time.Time{}
				switch want {
				case logoStart:
					m.logo.opened = ago(at)
				case logoWorking:
					m.running, m.agentTurn, m.turnStart, m.started = true, true, ago(at), ago(at)
				case logoDone:
					m.logo.done = ago(at / 3)
				}
				what := fmt.Sprintf("%dx%d %s at %v", sz.w, sz.h, name, at)
				if s, _ := m.logoNow(); s != want {
					t.Fatalf("%s: the logo is in state %d", what, s)
				}
				rows := strings.Split(m.View(), "\n")
				if len(rows) != sz.h {
					t.Fatalf("%s: %d rows", what, len(rows))
				}
				for i, l := range rows {
					if ansi.StringWidth(l) > sz.w {
						t.Fatalf("%s: row %d is %d wide", what, i, ansi.StringWidth(l))
					}
				}
				view := ansi.Strip(strings.Join(rows, "\n"))
				switch sz.form {
				case "tall":
					r := []rune(ansi.Strip(rows[1])) // under a blank row
					after := ""
					if len(r) > 2+logoWidth {
						after = string(r[2+logoWidth:])
					}
					// The CODE chip, blank early in the opening, may sit between
					// the logo and the details when they fit whole beside it.
					after = strings.TrimPrefix(strings.TrimPrefix(after, "  CODE "), strings.Repeat(" ", logoChipWidth))
					if len(r) < 2+logoWidth || string(r[:2]) != "  " || !logoRunes(r[2:2+logoWidth]) || !strings.HasPrefix(after, "    Kyro Code") {
						t.Errorf("%s: no logo beside the details:\n%s", what, view)
					}
					if want == logoIdle && !strings.Contains(view, "  "+idle+"    Kyro Code") && !strings.Contains(view, "  "+idle+"  CODE     Kyro Code") {
						t.Errorf("%s: not the still logo:\n%s", what, view)
					}
				case "line":
					r := []rune(ansi.Strip(rows[0]))
					if len(r) < 9 || string(r[:2]) != "  " || !logoRunes(r[2:6]) || string(r[6:9]) != " · " {
						t.Errorf("%s: no one-line header:\n%s", what, view)
					}
					if want == logoIdle && !strings.HasPrefix(view, "  KYRO · ") {
						t.Errorf("%s: not the still one-line form:\n%s", what, view)
					}
				case "none":
					if strings.Contains(view, "KYRO") || strings.Contains(view, idle) {
						t.Errorf("%s: a header with no room for it:\n%s", what, view)
					}
				}
			}
		}
	}
}

// logoRunes reports whether r is all characters a logo frame may hold.
func logoRunes(r []rune) bool {
	for _, c := range r {
		if !strings.ContainsRune(" KYRO▗▖▄▝▐▞▟▘▚▌▙▀▜▛█", c) && (c < 0x2800 || c > 0x28FF) {
			return false
		}
	}
	return true
}

// The screen timer runs for the logo only while its intro or its done wave
// moves, in the full window; idle never starts it.
func TestLogoTimer(t *testing.T) {
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	m := fullModel(t, 120, 40)
	m.Init()
	if s, _ := m.logoNow(); s != logoStart || !m.ticking {
		t.Fatalf("the intro does not start the timer: state %d, ticking %v", s, m.ticking)
	}
	if m.Update(tickMsg(time.Now())); !m.ticking {
		t.Fatal("the timer stops during the intro")
	}
	m.logo.opened = ago(3 * time.Second)
	if m.Update(tickMsg(time.Now())); m.ticking {
		t.Fatal("the timer runs on once the intro has settled")
	}
	if s, _ := m.logoNow(); s != logoIdle {
		t.Fatalf("after the intro the logo is in state %d", s)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if m.ticking {
		t.Fatal("idle starts the timer")
	}

	// A helper's turn ending is no done wave; the main turn's is, and it
	// starts the timer until it has settled.
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd, Sub: "scout"}))
	if s, _ := m.logoNow(); s != logoIdle || m.ticking {
		t.Fatalf("a helper's turn end: state %d, ticking %v", s, m.ticking)
	}
	m.running, m.agentTurn, m.turnStart = true, true, ago(time.Second)
	if s, tt := m.logoNow(); s != logoWorking || tt != 1000 {
		t.Fatalf("a turn running: state %d at %d ms", s, tt)
	}
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
	if s, _ := m.logoNow(); s != logoDone || !m.ticking {
		t.Fatalf("the turn's end: state %d, ticking %v", s, m.ticking)
	}
	m.endRun()
	if m.Update(tickMsg(time.Now())); !m.ticking {
		t.Fatal("the timer stops during the done wave")
	}
	m.logo.done = ago(time.Second)
	if m.Update(tickMsg(time.Now())); m.ticking {
		t.Fatal("the timer runs on once the done wave has settled")
	}

	// Outside the full window the logo is printed once, still: nothing to
	// move.
	p := memoryModel(t)
	p.Init()
	if p.ticking {
		t.Fatal("the intro starts the timer with no window to draw it in")
	}
}

// A permission box or a question waits for the user, so the logo rests on
// its still frame while one is open, and works again, in step with the
// turn, once it closes.
func TestLogoRestsWhileABoxWaits(t *testing.T) {
	for _, box := range []string{"permission", "question"} {
		m := fullModel(t, 120, 40)
		m.running, m.agentTurn, m.turnStart = true, true, time.Now().Add(-time.Second)
		if box == "permission" {
			m.perm = &permState{}
		} else {
			m.ask = &askState{}
		}
		if s, tt := m.logoNow(); s != logoIdle || tt != 0 {
			t.Errorf("%s open: state %d at %d ms", box, s, tt)
		}
		m.perm, m.ask = nil, nil
		if s, tt := m.logoNow(); s != logoWorking || tt != 1000 {
			t.Errorf("%s closed: state %d at %d ms", box, s, tt)
		}
	}
}

// The header is drawn again for each 100 ms frame while the logo moves,
// sooner than the 250 ms the rest of it waits, and the still logo never
// draws it again.
func TestLogoHeaderFrames(t *testing.T) {
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	head := func(m *model) string { return strings.Join(strings.Split(m.View(), "\n")[:5], "\n") }
	m := fullModel(t, 120, 40)
	m.Init()
	m.logo.opened = ago(1000 * time.Millisecond)
	first := head(m)
	m.logo.opened = ago(1100 * time.Millisecond)
	if head(m) == first {
		t.Error("intro: the header did not change for the next frame")
	}
	m.logo.opened = ago(3 * time.Second)
	m.logo.done = ago(200 * time.Millisecond)
	first = head(m)
	m.logo.done = ago(300 * time.Millisecond)
	if head(m) == first {
		t.Error("done wave: the header did not change for the next frame")
	}
	m.logo.done = ago(time.Second)
	head(m)
	at := m.fv.headAt
	head(m)
	if !m.fv.headAt.Equal(at) && m.fv.headAt.Sub(at) < 250*time.Millisecond {
		t.Error("idle: the still logo drew the header again")
	}
}

// The work view's heading has the logo's one-line form.
func TestWorkViewHeadingLogo(t *testing.T) {
	m := fullModel(t, 120, 40)
	m.work = &workView{}
	rows := strings.Split(m.viewWork(), "\n")
	head := ansi.Strip(rows[0])
	if !strings.HasPrefix(head, " KYRO  CODE   WORK  ·  ") || strings.Contains(head, "[K]") {
		t.Errorf("heading: %q", head)
	}
	if !strings.Contains(rows[0], logoLine(logoIdle, 0)) {
		t.Errorf("not the logo's one-line form: %q", rows[0])
	}
	if w := ansi.StringWidth(rows[0]); w != m.width-1 {
		t.Errorf("heading is %d wide", w)
	}
}

// The CODE chip follows KYRO in the tall header when the details beside the
// logo fit whole with it, appears late in the opening without moving
// anything, and goes first when the header is short of room.
func TestCodeChip(t *testing.T) {
	wide := fullModel(t, 300, 80)
	if v := ansi.Strip(wide.View()); !strings.Contains(v, "  CODE     Kyro Code") {
		t.Fatalf("no chip in a wide header:\n%s", v)
	}
	early := withChip(logoRows(logoStart, 0), logoStart, 0)
	late := withChip(logoRows(logoStart, logoChipAt), logoStart, logoChipAt)
	if strings.Contains(ansi.Strip(early[0]), "CODE") || !strings.Contains(ansi.Strip(late[0]), "CODE") {
		t.Fatalf("the chip appears once the letters have resolved: %q, %q", ansi.Strip(early[0]), ansi.Strip(late[0]))
	}
	for i := range early {
		if ansi.StringWidth(early[i]) != ansi.StringWidth(late[i]) || ansi.StringWidth(early[i]) != logoWidth+logoChipWidth {
			t.Fatalf("row %d changes width when the chip appears", i)
		}
	}
	// With a long folder the details need the room: the chip goes, the
	// folder and the mode stay whole.
	long := headerRows(t, 140, 40, "code/customer-portal-web-and-admin-dashboard/services/billing")
	v := strings.Join(long[:5], "\n")
	if strings.Contains(v, "CODE") || !strings.Contains(v, "billing · Auto") {
		t.Fatalf("the chip should give way to the folder:\n%s", v)
	}
	if b := ansi.Strip(Banner([]string{"Kyro Code"}, 80)); !strings.Contains(b, "  CODE     Kyro Code") {
		t.Fatalf("the printed banner has the chip:\n%s", b)
	}
}
