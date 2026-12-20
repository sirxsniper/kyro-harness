package tui

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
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
	return append(ts, 1, 37, 99, 150, 777, 1234, 2299, 2699, 4799, 9601)
}

func logoText(s logoState, t int) string { return ansi.Strip(strings.Join(logoRows(s, t), "\n")) }

// logoText4 is the logo with the chip, without colours.
func logoText4(s logoState, t int) string { return ansi.Strip(strings.Join(logoRows4(s, t), "\n")) }

// colourful draws with true colour on a dark background for the test.
func colourful(t *testing.T) {
	t.Helper()
	useKyro(t)
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	buildStyles()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
		buildStyles()
	})
}

// withOpening lets the logo's opening play for the test.
func withOpening(t *testing.T) {
	t.Helper()
	openingPlays = true
	t.Cleanup(func() { openingPlays = false })
}

// fakeClock is a clock a test moves on.
type fakeClock struct{ at time.Time }

func (c *fakeClock) now() time.Time { return c.at }
func (c *fakeClock) set(base time.Time, ms int) {
	c.at = base.Add(time.Duration(ms) * time.Millisecond)
}

// The still logo is these characters, and Banner shows it with CODE down
// its chip.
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
	banner := strings.Split(ansi.Strip(Banner([]string{"Kyro Code", "a model", "~/code"}, 100)), "\n")
	four := strings.Split(logoText4(logoIdle, 0), "\n")
	info := []string{"Kyro Code", "a model", "~/code", ""}
	if len(banner) != 4 {
		t.Fatalf("banner: %q", banner)
	}
	for i, row := range banner {
		if got := strings.TrimRight(row, " "); got != strings.TrimRight("  "+four[i]+"    "+info[i], " ") {
			t.Errorf("banner row %d: %q", i+1, row)
		}
	}
}

// The logo with the chip is 2.3's block: KYRO half a row lower, the chip
// as tall as the four rows.
func TestLogoChipSettled(t *testing.T) {
	colourful(t)
	want := []string{
		"▄▄  ▄▄  ▄▄  ▄▄  ▄▄▄▄▄▖  ▗▄▄▄▄▖  ▏C▕",
		"██▄▟▛▘  ▝█▙▟█▘  ██  ██  ██  ██  ▏O▕",
		"██▀▜▙▖    ██    ██▀▜█▌  ██  ██  ▏D▕",
		"▀▀  ▀▀    ▀▀    ▀▀  ▀▀  ▝▀▀▀▀▘  ▏E▕",
	}
	if got := logoText4(logoIdle, 0); got != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
	// KYRO alone is as it was.
	if got := logoText(logoIdle, 0); got != "██ ▗█▛  ▜█▖▗█▛  ██▀▀█▙  ▟█▀▀█▙\n████▌    ▀██▀   ██▄▄█▛  ██  ██\n██ ▝█▙    ██    ██ ▝█▙  ▜█▄▄█▛" {
		t.Fatalf("KYRO alone:\n%s", got)
	}
}

// Every frame of every state is 30 cells wide and 3 rows tall, with the
// chip 35 wide and 4 tall, and the one-line form 4 cells wide.
func TestLogoSizeInEveryFrame(t *testing.T) {
	for _, colours := range []bool{false, true} {
		if colours {
			colourful(t)
		}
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
				four := logoRows4(st.s, tt)
				if len(four) != 4 {
					t.Fatalf("%s at %d ms: %d rows with the chip", st.name, tt, len(four))
				}
				for i, row := range four {
					if w := ansi.StringWidth(row); w != logoWidth4 || cellWidth(row) != logoWidth4 {
						t.Fatalf("%s at %d ms: row %d with the chip is %d wide: %q", st.name, tt, i+1, w, ansi.Strip(row))
					}
				}
				if w := ansi.StringWidth(logoLine(st.s, tt)); w != 4 {
					t.Fatalf("%s at %d ms: the one-line form is %d wide", st.name, tt, w)
				}
			}
		}
	}
}

// Start is the still logo from 2.7 s (KYRO alone from 2.3 s), done from
// 0.8 s, and working in its rest between bands; every frame before that
// moves.
func TestLogoSettles(t *testing.T) {
	idle := logoCells(logoIdle, 0)
	idle4 := logoCells4(logoIdle, 0)
	for _, tt := range logoTestTimes() {
		frame := tt%100 == 0
		if logoCells(logoIdle, tt) != idle || logoCells4(logoIdle, tt) != idle4 {
			t.Fatalf("idle moves at %d ms", tt)
		}
		switch still := logoCells(logoStart, tt) == idle; {
		case tt >= logoIntroKyro && !still:
			t.Errorf("start moves at %d ms", tt)
		case frame && tt < 2200 && still:
			t.Errorf("start is still at %d ms", tt)
		}
		switch still := logoCells4(logoStart, tt) == idle4; {
		case tt >= logoIntro && !still:
			t.Errorf("start with the chip moves at %d ms", tt)
		case frame && tt < logoIntro && still:
			t.Errorf("start with the chip is still at %d ms", tt)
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
	if txt := logoText4(logoStart, 0); strings.TrimSpace(strings.ReplaceAll(txt, "\n", "")) != "" {
		t.Errorf("the intro starts with something:\n%s", txt)
	}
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
	colourful(t)
	for _, st := range logoStates {
		for _, tt := range logoTestTimes() {
			a, b := logoRows(st.s, tt), logoRows(st.s, tt)
			if strings.Join(a, "\n") != strings.Join(b, "\n") || logoLine(st.s, tt) != logoLine(st.s, tt) ||
				strings.Join(logoRows4(st.s, tt), "\n") != strings.Join(logoRows4(st.s, tt), "\n") {
				t.Fatalf("%s at %d ms draws two frames", st.name, tt)
			}
		}
	}
	if logoText(logoStart, 1000) == logoText(logoStart, 1100) {
		t.Error("the dust does not move from one frame to the next")
	}
}

// chipText is the chip's three cells on each row, without colours.
func chipText(s logoState, t int) []string {
	var out []string
	for _, row := range strings.Split(logoText4(s, t), "\n") {
		r := []rune(row)
		out = append(out, string(r[logoWidth+2:]))
	}
	return out
}

// lightAt is where the light is on the chip in state s at t (row, column
// of the chip), with true colour: the cell drawn in the text colour on a
// lit fill; (-1, -1) for none.
func lightAt(s logoState, t int) (int, int) {
	cells := logoCells4(s, t)
	for r := 0; r < 4; r++ {
		for c := 2; c < logoChipCells; c++ {
			cell := cells[r][logoWidth+c]
			if cell.bg.to != nil {
				return r, c
			}
		}
	}
	return -1, -1
}

// The chip's opening: its rows grow from the top, its letters come top to
// bottom, the light runs round once clockwise, and from 2.7 s it is still.
func TestLogoChipOpening(t *testing.T) {
	colourful(t)
	for tt := 0; tt <= 3000; tt += 100 {
		rows := chipText(logoStart, tt)
		for r := 0; r < 4; r++ {
			if blank := strings.TrimSpace(rows[r]) == ""; blank != (tt < chipRowAt+100*r) {
				t.Errorf("%d ms: row %d blank %v: %q", tt, r, blank, rows[r])
			}
			if has := strings.ContainsRune(rows[r], chipWord[r]); has != (tt >= chipLetterAt+100*r) {
				t.Errorf("%d ms: letter %c there %v", tt, chipWord[r], has)
			}
		}
		r, c := lightAt(logoStart, tt)
		switch {
		case tt >= chipLightAt && tt < logoIntro:
			want := chipRound[(tt-chipLightAt)/100]
			if r != want[0] || c != want[1] {
				t.Errorf("%d ms: the light at (%d, %d), want %v", tt, r, c, want)
			}
		case r >= 0:
			t.Errorf("%d ms: a light at (%d, %d)", tt, r, c)
		}
	}
	if logoCells4(logoStart, logoIntro) != logoCells4(logoIdle, 0) {
		t.Fatal("not settled at 2.7 s")
	}
	// The frames 2.4's table shows, with the head and its trail.
	if got := chipText(logoStart, 1300); strings.Join(got, "|") != "▏ ▕|▏ ▕|▏ ▕|   " {
		t.Errorf("1300: %q", got)
	}
	if got := chipText(logoStart, 1500); strings.Join(got, "|") != "▏C▕|▏O▕|▏ ▕|▏ ▕" {
		t.Errorf("1500: %q", got)
	}
	cells := logoCells4(logoStart, 1800)
	if trail := cells[0][logoWidth+2]; trail.tone.to != &cText || trail.tone.k != 0.5 {
		t.Errorf("1800: no trail before the head: %+v", trail)
	}
}

// Working: the light runs round the chip from 1.6 s to 2.6 s of each
// period, after the band; after a turn the letters flash top to bottom.
func TestLogoChipWorkingAndDone(t *testing.T) {
	colourful(t)
	for tt := 0; tt < 3*logoPeriod; tt += 100 {
		ph := tt % logoPeriod
		r, c := lightAt(logoWorking, tt)
		if lit := r >= 0; lit != (ph >= chipWorkLight && ph < logoWorkFor) {
			t.Errorf("working %d ms: light %v at (%d, %d)", tt, lit, r, c)
		}
		if k := logoKeyOf(logoWorking, tt); (k == logoKey{}) != (ph >= logoWorkFor) {
			t.Errorf("working %d ms: keyed %v", tt, k)
		}
	}
	for tt := 0; tt <= logoDoneFor; tt += 100 {
		cells := logoCells4(logoDone, tt)
		for r := 0; r < 4; r++ {
			letter := cells[r][logoWidth+3]
			flash := tt >= chipDoneAt+100*r && tt < chipDoneAt+100*r+100
			if (letter.tone.from == &cText) != flash || letter.ch != chipWord[r] {
				t.Errorf("done %d ms: letter %c %+v, flash %v", tt, chipWord[r], letter.tone, flash)
			}
		}
	}
}

// The chip's colours: with true colour the fill on its twelve cells, the
// rails from the accent colour at the top to cyan at the bottom, the
// letters light and bold; with 16 colours each row reversed in the accent
// colour; with none, reversed and bold with no colour codes.
func TestLogoChipColours(t *testing.T) {
	colourful(t)
	rows := logoRows4(logoIdle, 0)
	fill := strings.TrimPrefix(shade(cInfoBG), "#")
	for r, row := range rows {
		cells := strings.Split(row, "\x1b[0m")
		chip := strings.Join(cells[len(cells)-4:], "")
		if !hasRGB(chip, "#"+fill) && !strings.Contains(chip, "48;2;") {
			t.Errorf("row %d: no fill: %q", r, chip)
		}
	}
	if !hasRGB(rows[0], "#7FA5FF") || !hasRGB(rows[3], "#5ED3E0") {
		t.Errorf("rails: %q / %q", rows[0], rows[3])
	}
	for r := range rows {
		if !hasRGB(rows[r], "#BFD2FF") || !strings.Contains(rows[r], "1;") {
			t.Errorf("row %d: the letter is not light and bold: %q", r, rows[r])
		}
	}
	cells := logoCells4(logoIdle, 0)
	for r := 0; r < 4; r++ {
		for c := 2; c < logoChipCells; c++ {
			if cells[r][logoWidth+c].bg.from != &cInfoBG {
				t.Errorf("cell (%d, %d) has no fill", r, c)
			}
		}
	}

	lipgloss.SetColorProfile(termenv.ANSI)
	buildStyles()
	for r, row := range logoRows4(logoIdle, 0) {
		chip := []rune(ansi.Strip(row))[logoWidth+2:]
		if string(chip) != " "+string(chipWord[r])+" " || !strings.Contains(row, "7") {
			t.Errorf("16 colours, row %d: %q %q", r, string(chip), row)
		}
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	buildStyles()
	for r, row := range logoRows4(logoIdle, 0) {
		if strings.Contains(row, "38;") || strings.Contains(row, "48;") || !strings.Contains(row, "\x1b[1;7m") && !strings.Contains(row, "\x1b[7;1m") && !(strings.Contains(row, "1") && strings.Contains(row, "7m")) {
			t.Errorf("no colour, row %d: %q", r, row)
		}
	}
}

// The glyphs every console font has: the safe block is 2.3's, and no frame
// holds anything else.
func TestLogoSafeGlyphs(t *testing.T) {
	t.Setenv("KYRO_GLYPHS", "safe")
	colourful(t)
	want := strings.Join([]string{
		"▄▄  ▄▄  ▄▄  ▄▄  ▄▄▄▄▄▄  ▄▄▄▄▄▄   C ",
		"██▄██▀  ▀████▀  ██  ██  ██  ██   O ",
		"██▀██▄    ██    ██▀██▌  ██  ██   D ",
		"▀▀  ▀▀    ▀▀    ▀▀  ▀▀  ▀▀▀▀▀▀   E ",
	}, "\n")
	if got := logoText4(logoIdle, 0); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, st := range logoStates {
		for _, tt := range logoTestTimes() {
			for _, frame := range []string{logoText4(st.s, tt), logoText(st.s, tt), ansi.Strip(logoLine(st.s, tt))} {
				for _, r := range frame {
					if r > 0xFF && !strings.ContainsRune("▀▄█▌▐", r) {
						t.Fatalf("%s at %d ms: %q in\n%s", st.name, tt, r, frame)
					}
				}
			}
		}
	}
	t.Setenv("KYRO_GLYPHS", "full")
	if !strings.Contains(logoText4(logoIdle, 0), "▏C▕") {
		t.Fatal("KYRO_GLYPHS=full")
	}
}

// The screen stays still with Motion reduced, KYRO_REDUCE_MOTION, no
// colour and a dumb terminal: the logo idle, no timer for it, Bypass's
// border still.
func TestMotionOff(t *testing.T) {
	colourful(t)
	old := motionProfile
	t.Cleanup(func() { motionProfile = old; setMotion("") })
	reduced := ""
	check := func(what string, still bool) {
		t.Helper()
		m := fullModel(t, 120, 40)
		setMotion(reduced) // as the settings say, which the screen took up as it was made
		m.logo.opened = time.Now().Add(-500 * time.Millisecond)
		s, _ := m.logoNow()
		if (s == logoIdle) != still || m.logoMoving() == still || bypassMoves() == still {
			t.Fatalf("%s: state %d, moving %v, bypass %v", what, s, m.logoMoving(), bypassMoves())
		}
	}
	check("normal", false)
	reduced = "reduced"
	check("reduced", true)
	reduced = ""
	t.Setenv("KYRO_REDUCE_MOTION", "1")
	check("KYRO_REDUCE_MOTION=1", true)
	t.Setenv("KYRO_REDUCE_MOTION", "0")
	check("KYRO_REDUCE_MOTION=0", false)
	t.Setenv("TERM", "dumb")
	check("TERM=dumb", true)
	t.Setenv("TERM", "xterm-256color")
	motionProfile = func() termenv.Profile { return termenv.Ascii }
	check("no colour", true)
	// The setting from /settings.
	motionProfile = old
	m := memoryModel(t)
	m.configItem("motion")
	m.pick.sel = 1
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.o.Settings.Motion != "reduced" || motionOK() {
		t.Fatalf("the setting: %q %v", m.o.Settings.Motion, motionOK())
	}
	setMotion("")
}

// The header's give-way order: the logo with the chip while everything
// beside it fits whole, then KYRO alone, then the details alone, then the
// one-line header.
func TestHeaderChipGivesWayFirst(t *testing.T) {
	setHome(t, "/home/sam")
	form := func(w, h int) string {
		m := fullModel(t, w, h)
		m.o.Version = "v0.1.67"
		m.o.Root = "/home/sam/code/notes"
		m.hw = hwInfo{}
		m.fv.headAt = time.Time{}
		rows := strings.Split(ansi.Strip(m.View()), "\n")
		head := strings.Join(rows[:6], "\n")
		switch {
		case strings.Contains(head, "▏C▕") || strings.Contains(head, " C "):
			return "chip"
		case strings.Contains(head, "▜█▄▄█▛"):
			return "kyro"
		case strings.HasPrefix(rows[0], "  KYRO"):
			return "line"
		case strings.Contains(head, "Kyro Code"):
			return "info"
		}
		return "none:\n" + head
	}
	seen := map[string]bool{}
	last := ""
	for w := 200; w >= 72; w -= 2 {
		f := form(w, 40)
		seen[f] = true
		if last != "" && f != last {
			order := map[string]int{"chip": 0, "kyro": 1, "info": 2, "line": 3}
			if order[f] < order[last] {
				t.Fatalf("%d: %s after %s", w, f, last)
			}
		}
		last = f
	}
	if f := form(70, 40); f != "line" {
		t.Fatalf("70 wide: %s", f)
	}
	for _, f := range []string{"chip", "kyro"} {
		if !seen[f] {
			t.Errorf("never %s: %v", f, seen)
		}
	}
	if f := form(200, 40); f != "chip" {
		t.Fatalf("200 wide: %s", f)
	}
}

// The opening starts with the first frame drawn, not when the program
// starts: on Windows that can come hundreds of ms later.
func TestLogoClockStartsAtFirstFrame(t *testing.T) {
	withOpening(t)
	clock := &fakeClock{at: time.Now()}
	base := clock.at
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir(), FullWindow: true})
	m.logo.clock = clock.now
	m.Init()
	clock.set(base, 800)
	m.Update(teaSize(120, 40))
	if s, tt := m.logoNow(); s != logoStart || tt != 0 {
		t.Fatalf("at the first frame: state %d at %d ms", s, tt)
	}
	if !m.ticking {
		t.Fatal("no timer for the opening")
	}
	clock.set(base, 800+2600)
	if s, tt := m.logoNow(); s != logoStart || tt != 2600 {
		t.Fatalf("state %d at %d ms", s, tt)
	}
	clock.set(base, 800+2700)
	if s, _ := m.logoNow(); s != logoIdle {
		t.Fatalf("still opening: %d", s)
	}
}

// inlineModel is a classic screen of w by h with its logo on clock, its
// first size not yet given.
func inlineModel(t *testing.T, clock *fakeClock, notice string) *model {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: "/home/sam/code/notes", Settings: &config.Settings{}, MemDir: t.TempDir(), StartNotice: notice, Version: "v0.1.67"})
	m.logo.clock = clock.now
	return m
}

// drain runs cmd and every command it batches or sequences, giving the
// renderer what is printed; timers are left.
func drainPrints(f *tea.Frames, cmd tea.Cmd) {
	for _, msg := range quickMsgs(cmd) {
		f.Do(msg)
	}
}

// The inline screen plays the banner's opening where the header will be
// printed: nothing goes into the scrollback while it plays, and once it
// settles the header is printed once, still, with what was held after it.
func TestInlineBannerIntro(t *testing.T) {
	withOpening(t)
	setHome(t, "/home/sam")
	const w, h = 100, 30
	clock := &fakeClock{at: time.Now()}
	base := clock.at
	m := inlineModel(t, clock, "the start notice")
	f, vt := inlineScreen(w, h, false)
	m.Update(teaSize(w, h))
	if m.intro == nil || len(m.intro.held) == 0 || len(m.pending) != 0 {
		t.Fatalf("no opening: %+v, %d waiting", m.intro, len(m.pending))
	}
	for _, at := range []int{0, 1000, 1800, 2600} {
		clock.set(base, at)
		f.Draw(m.View())
		rows := vt.screen()
		logo := strings.Split(logoText4(logoStart, at), "\n")
		for i, l := range logo {
			if got, want := strings.TrimRight(rows[1+i], " "), strings.TrimRight("  "+l, " "); !strings.HasPrefix(got, want) {
				t.Fatalf("%d ms: row %d is %q, want %q", at, 1+i, got, want)
			}
		}
		if strings.TrimSpace(strings.Join(vt.history, "")) != "" || strings.Contains(strings.Join(rows, "\n"), "the start notice") {
			t.Fatalf("%d ms: printed while it plays: %q", at, vt.history)
		}
	}
	clock.set(base, logoIntro)
	_, cmd := m.Update(tickMsg(clock.at))
	if m.intro != nil {
		t.Fatal("the opening did not end")
	}
	drainPrints(f, cmd)
	f.Draw(m.View())
	screen := strings.Join(vt.screen(), "\n")
	settled := strings.Split(logoText4(logoIdle, 0), "\n")[0]
	if strings.Count(screen, settled) != 1 || !strings.Contains(screen, "the start notice") ||
		strings.Index(screen, settled) > strings.Index(screen, "the start notice") {
		t.Fatalf("after:\n%s", screen)
	}

	// A key ends it at once, in the same order.
	clock.set(base, 0)
	m = inlineModel(t, clock, "the start notice")
	m.Update(teaSize(w, h))
	clock.set(base, 500)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if m.intro != nil || len(m.pending) < 2 || !strings.Contains(ansi.Strip(m.pending[0]), "Kyro Code") || !strings.Contains(ansi.Strip(m.pending[len(m.pending)-1]), "the start notice") {
		t.Fatalf("after a key: %v %q", m.intro, m.pending)
	}
	// So does a resize.
	m = inlineModel(t, clock, "")
	m.Update(teaSize(w, h))
	m.Update(teaSize(w-10, h))
	if m.intro != nil {
		t.Fatal("a resize left it playing")
	}
	// A short window, or no motion, prints the header at once.
	m = inlineModel(t, clock, "")
	m.Update(teaSize(w, 15))
	if m.intro != nil || len(m.pending) == 0 {
		t.Fatal("a short window plays it")
	}
}

// No row of the work view's head runs past the window, however many runs
// its counts name.
func TestWorkViewHeadFits(t *testing.T) {
	ended := time.Now()
	var runs []agent.Run
	for i := 0; i < 45; i++ {
		r := agent.Run{ID: i + 1, Role: "explorer", Task: "look", Started: ended.Add(-time.Minute)}
		switch {
		case i < 12:
		case i < 42:
			r.Ended, r.State = ended, "done"
		case i < 44:
			r.Ended, r.State = ended, "stopped"
		default:
			r.Ended, r.State = ended, "failed"
		}
		runs = append(runs, r)
	}
	for _, sz := range [][2]int{{80, 34}, {70, 34}, {60, 34}, {100, 40}} {
		m := fullModel(t, sz[0], sz[1])
		m.fr.runs = func() []agent.Run { return runs }
		m.work = &workView{}
		rows := strings.Split(m.viewWork(), "\n")
		if !strings.Contains(ansi.Strip(strings.Join(rows[:4], "\n")), "12 running") {
			t.Fatalf("%v: no counts\n%s", sz, ansi.Strip(strings.Join(rows[:5], "\n")))
		}
		for i, r := range rows[:5] {
			if w := ansi.StringWidth(r); w > max(sz[0]-1, 60) {
				t.Fatalf("%v: row %d is %d wide: %q", sz, i, w, ansi.Strip(r))
			}
		}
	}
}

// The start banner's hints keep to the window's width at any width, so
// the opening and the header it prints take the same rows.
func TestBannerHintsFit(t *testing.T) {
	for _, resumed := range []bool{false, true} {
		for w := 60; w <= 100; w++ {
			m := memoryModel(t)
			m.o.Resumed = resumed
			m.Update(teaSize(w, 30))
			rows := strings.Split(ansi.Strip(m.headerAt(w, logoIdle, 0)), "\n")
			tips := rows[len(rows)-2]
			if ansi.StringWidth(tips) > w || !strings.HasPrefix(tips, "  / commands") && !strings.HasPrefix(tips, "  Reopened the last session · / commands") {
				t.Fatalf("%d, resumed %v: %q", w, resumed, tips)
			}
		}
	}
}

// The work view's head: the logo with the chip in a window of 30 rows and
// 80 columns or more, KYRO alone from 60, else one line; it moves with the
// turn.
func TestWorkViewLogoHead(t *testing.T) {
	for _, sz := range []struct {
		w, h int
		four bool
	}{{100, 30, true}, {100, 29, false}, {79, 40, false}, {59, 40, false}, {120, 40, true}} {
		m := fullModel(t, sz.w, sz.h)
		m.work = &workView{}
		rows := strings.Split(ansi.Strip(m.viewWork()), "\n")
		if four := strings.Contains(rows[0], "C") && strings.Contains(rows[3], "E") && strings.Contains(rows[0], "WORK"); four != sz.four {
			t.Fatalf("%dx%d: the head\n%s", sz.w, sz.h, strings.Join(rows[:5], "\n"))
		}
		// Below 80 columns the chip gives way first, to KYRO alone, which
		// gives way to one line below 60 or 30 rows.
		three := !sz.four && sz.h >= 30 && sz.w >= 60
		if three && (!strings.HasPrefix(rows[0], " "+strings.Split(logoText(logoIdle, 0), "\n")[0]+"    WORK") || !strings.HasPrefix(rows[3], "─")) {
			t.Fatalf("%dx%d: no KYRO alone\n%s", sz.w, sz.h, strings.Join(rows[:5], "\n"))
		}
		if !sz.four && !three && !strings.HasPrefix(rows[0], " KYRO  WORK  ·  ") {
			t.Fatalf("%dx%d: %q", sz.w, sz.h, rows[0])
		}
		if len(rows) != max(sz.h, 16) {
			t.Fatalf("%dx%d: %d rows", sz.w, sz.h, len(rows))
		}
	}
	colourful(t)
	m := fullModel(t, 120, 40)
	m.work = &workView{}
	clock := &fakeClock{at: time.Now()}
	m.logo.clock = clock.now
	head := func() string { return strings.Join(strings.Split(m.viewWork(), "\n")[:4], "\n") }
	idle := head()
	if head() != idle {
		t.Fatal("idle moves")
	}
	m.running, m.agentTurn, m.turnStart = true, true, clock.at
	clock.set(m.turnStart, 1000)
	band := head()
	clock.set(m.turnStart, 1900)
	if band == idle || head() == band {
		t.Fatal("no band in the work view's head")
	}
	m.running, m.agentTurn = false, false
	m.logo.done = clock.at
	clock.set(m.logo.done, 300)
	if head() == idle {
		t.Fatal("no wave in the work view's head")
	}
	if !m.logoMoving() {
		t.Fatal("the work view's wave has no timer")
	}
}

// kyro setup's header, not on a terminal: printed once, still.
func TestSetupHeaderStill(t *testing.T) {
	old := headerTerminal
	headerTerminal = func() bool { return false }
	t.Cleanup(func() { headerTerminal = old })
	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w
	Header([]string{"Kyro Code", "setup"}, "tips", 100)
	os.Stdout = stdout
	w.Close()
	b := make([]byte, 1<<16)
	n, _ := r.Read(b)
	out := string(b[:n])
	if strings.Count(ansi.Strip(out), "Kyro Code") != 1 || regexp.MustCompile(`\x1b\[\d+A`).MatchString(out) {
		t.Fatalf("output: %q", out)
	}
}

// The header has the logo in every state at the sizes it was laid out at
// before: beside the details in a tall window, the one-line form in a
// short or narrow one, and no header in a very short one.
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
					if len(r) < 2+logoWidth || string(r[:2]) != "  " || !logoRunes(r[2:2+logoWidth]) || !strings.Contains(string(r), "Kyro Code") {
						t.Errorf("%s: no logo beside the details:\n%s", what, view)
					}
					if want == logoIdle && !strings.Contains(view, "  "+idle+"    Kyro Code") && !strings.Contains(view, "▏C▕    Kyro Code") && !strings.Contains(view, " C     Kyro Code") {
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

// The screen timer runs for the logo only while its opening or its done
// wave moves, where it is drawn afresh; idle never starts it.
func TestLogoTimer(t *testing.T) {
	withOpening(t)
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	m := fullModel(t, 120, 40)
	m.Init()
	if s, _ := m.logoNow(); s != logoStart || !m.ticking {
		t.Fatalf("the opening does not start the timer: state %d, ticking %v", s, m.ticking)
	}
	if m.Update(tickMsg(time.Now())); !m.ticking {
		t.Fatal("the timer stops during the opening")
	}
	m.logo.opened = ago(3 * time.Second)
	if m.Update(tickMsg(time.Now())); m.ticking {
		t.Fatal("the timer runs on once the opening has settled")
	}
	if s, _ := m.logoNow(); s != logoIdle {
		t.Fatalf("after the opening the logo is in state %d", s)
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

	// The inline screen plays the opening too, at the top of its live area.
	p := memoryModel(t)
	if p.intro == nil || !p.ticking {
		t.Fatalf("no opening inline: %v %v", p.intro, p.ticking)
	}
	// After it no window draws the logo: the done wave needs no timer.
	p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	p.logo.done = time.Now()
	if p.logoMoving() {
		t.Fatal("the done wave moves with nothing drawing it")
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

// The gradient runs from the accent colour at the top left to cyan at the
// bottom right, on a slant.
func TestLogoGradient(t *testing.T) {
	colourful(t)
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
	four := logoCells4(logoIdle, 0)
	if c := four[3][29].tone; c.k < 0.99 {
		t.Errorf("4 rows, bottom right: %+v", c)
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

// With 16 colours the settled KYRO is the accent colour and cyan, and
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
