package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// paintIn draws in true colour (or another profile) on a dark terminal
// until the test ends, with the kyro theme.
func paintIn(t *testing.T, p termenv.Profile) {
	t.Helper()
	useKyro(t)
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	lipgloss.SetColorProfile(p)
	lipgloss.SetHasDarkBackground(true)
	applyTheme(builtinThemes[0])
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
		applyTheme(builtinThemes[0])
	})
}

// frameModel is a model over a (a fresh one when nil) at 140 by 40, with
// Bypass's motion on a test clock.
func frameModel(t *testing.T, a *agent.Agent) (*model, *testClock) {
	t.Helper()
	if a == nil {
		c := provider.New("http://127.0.0.1:1", "")
		a = agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(140, 40))
	c := &testClock{t: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}
	m.bp.now, m.bx.now = c.now, c.now
	return m, c
}

// boxBorder is the message box's top border as drawn now ("" when there
// is none).
func boxBorder(m *model) string {
	for _, l := range strings.Split(m.bottomArea(), "\n") {
		if strings.Contains(ansi.Strip(l), "╭") {
			return l
		}
	}
	return ""
}

// The theme's orange, pink, purple and red as the kyro theme has them on
// a dark terminal.
const (
	kyroOrange = "#F08A5D"
	kyroPink   = "#E07BB0"
	kyroPurple = "#B48CFF"
	kyroRed    = "#FF6B5E"
)

// In Bypass the message box's border runs through the theme's orange, pink
// and purple, and the prompt mark is »; not otherwise, and red is gone. It
// flows a cell for each step of its own timer while the agent's turn
// runs, and holds still while Kyro waits: idle, while a box waits for an
// answer, and once the turn has ended, where it stopped. The screen's own
// ticks never move it.
func TestBypassBorderFlowsOnlyWhileATurnRuns(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	m, c := frameModel(t, nil)
	box := m.bottomArea()
	if strings.Contains(box, "»") || !strings.Contains(ansi.Strip(box), "› ") || hasRGB(boxBorder(m), kyroOrange) || hasRGB(boxBorder(m), kyroPurple) {
		t.Fatalf("Ask: %q", box)
	}
	m.setMode(permission.Full)
	border := boxBorder(m)
	for _, hex := range []string{kyroOrange, kyroPink, kyroPurple} {
		if !hasRGB(m.bottomArea(), hex) {
			t.Errorf("the border has no %s", hex)
		}
	}
	if hasRGB(m.bottomArea(), kyroRed) {
		t.Error("red is gone from the message box")
	}
	if box := ansi.Strip(m.bottomArea()); !strings.Contains(box, "» ") || strings.Contains(box, "› ") {
		t.Fatalf("the prompt mark: %q", box)
	}
	c.add(5 * time.Second) // the toast has gone; idle, nothing moves
	m.Update(tickMsg(c.now()))
	if boxBorder(m) != border || m.bp.armed {
		t.Fatal("the border moved, or its timer runs, while Kyro waits")
	}
	// A turn runs: the border's timer is armed, one step at a time.
	m.running, m.agentTurn, m.turnStart = true, true, c.now()
	m.Update(tickMsg(c.now()))
	if !m.bp.armed || m.flowOn() != nil {
		t.Fatal("one step of the border's timer is armed as the turn runs")
	}
	prev := boxBorder(m)
	for i := 1; i <= 3; i++ {
		for range 5 {
			c.add(100 * time.Millisecond)
			m.Update(tickMsg(c.now()))
		}
		if boxBorder(m) != prev {
			t.Fatal("the screen's ticks move the border")
		}
		m.Update(flowMsg{})
		now := boxBorder(m)
		if m.bp.phase != i || now == prev || ansi.Strip(now) != ansi.Strip(prev) || !m.bp.armed {
			t.Fatalf("step %d: phase %d, armed %v", i, m.bp.phase, m.bp.armed)
		}
		prev = now
	}
	// A box or a question waits for the user: the border holds, the step
	// on its way moves nothing, and no new one is armed.
	for _, open := range []func(){
		func() {
			m.perm = &permState{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "ls"}, shown: c.now()}
		},
		func() { m.ask = &askState{shown: c.now()} },
	} {
		held := boxBorder(m)
		open()
		inBox := boxBorder(m)
		m.Update(flowMsg{})
		m.Update(tickMsg(c.now()))
		if boxBorder(m) != inBox || m.bp.phase != 3 || m.bp.armed || m.flowing() {
			t.Fatalf("it flows while a box waits for the user: phase %d, armed %v", m.bp.phase, m.bp.armed)
		}
		m.perm, m.ask = nil, nil
		m.Update(tickMsg(c.now()))
		if boxBorder(m) != held || !m.bp.armed {
			t.Fatal("the box closed: the border goes on from where it held")
		}
	}
	m.Update(flowMsg{})
	if m.bp.phase != 4 {
		t.Fatalf("phase %d", m.bp.phase)
	}
	// The turn ends: held where it stopped.
	m.running, m.logo.done = false, c.now()
	held := boxBorder(m)
	m.Update(flowMsg{})
	c.add(3 * time.Second)
	m.Update(tickMsg(c.now()))
	if boxBorder(m) != held || m.flowPhase() != 4 || m.bp.armed {
		t.Fatalf("not held where it stopped: phase %d", m.flowPhase())
	}
	m.setMode(permission.Auto)
	if b := boxBorder(m); hasRGB(b, kyroOrange) || hasRGB(b, kyroPurple) {
		t.Fatal("out of Bypass the border is plain")
	}
}

// The border's phase never goes back: a ! command and the next turn go on
// from where it held, and it never moves during the command.
func TestBorderPhaseNeverGoesBack(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	m, c := frameModel(t, nil)
	m.setMode(permission.Full)
	m.running, m.agentTurn, m.turnStart = true, true, c.now()
	for range 7 {
		m.Update(tickMsg(c.now()))
		m.Update(flowMsg{})
	}
	m.endRun()
	m.logo.done = c.now()
	held := boxBorder(m)
	c.add(time.Second)
	m.startShell("true")
	m.Update(tickMsg(c.now()))
	m.Update(flowMsg{})
	if m.bp.phase != 7 || boxBorder(m) != held || m.bp.armed {
		t.Fatalf("during a ! command: phase %d", m.bp.phase)
	}
	m.endRun()
	c.add(time.Second)
	m.running, m.agentTurn, m.turnStart = true, true, c.now()
	if boxBorder(m) != held {
		t.Fatal("the next turn starts from another place")
	}
	m.Update(tickMsg(c.now()))
	m.Update(flowMsg{})
	if m.bp.phase != 8 {
		t.Fatalf("the next turn: phase %d", m.bp.phase)
	}
}

// The loop has few colours: the top border at 140 columns is drawn in at
// most 13 runs of one colour, wherever it has flowed to.
func TestBorderFewColourRuns(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	m, _ := frameModel(t, nil)
	m.setMode(permission.Full)
	for phase := 0; phase < 300; phase += 7 {
		m.bp.phase = phase
		if n := strings.Count(boxBorder(m), "38;2;"); n == 0 || n > 13 {
			t.Fatalf("phase %d: %d runs of colour", phase, n)
		}
	}
}

// Over SSH the border moves a cell every 400 ms, where each redraw
// crosses the network; otherwise every flowStep.
func TestBorderStepOverSSH(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	if flowEvery() != flowStep || flowStep != 130*time.Millisecond {
		t.Fatalf("locally: %v", flowEvery())
	}
	t.Setenv("SSH_TTY", "/dev/pts/3")
	if flowEvery() != 400*time.Millisecond {
		t.Fatalf("SSH_TTY: %v", flowEvery())
	}
	t.Setenv("SSH_TTY", "")
	t.Setenv("SSH_CONNECTION", "10.0.0.2 52144 10.0.0.1 22")
	if flowEvery() != 400*time.Millisecond {
		t.Fatalf("SSH_CONNECTION: %v", flowEvery())
	}
	paintIn(t, termenv.TrueColor)
	m, c := frameModel(t, nil)
	m.setMode(permission.Full)
	m.running, m.agentTurn, m.turnStart = true, true, c.now()
	cmd := m.flowOn()
	began := time.Now()
	if cmd == nil {
		t.Fatal("no step armed")
	}
	if _, ok := cmd().(flowMsg); !ok || time.Since(began) < 390*time.Millisecond {
		t.Fatalf("the step came after %v", time.Since(began))
	}
}

// Without true colour or 256 colours, Bypass's colours are solid and
// nothing moves: the border and the prompt mark are orange, the pill is
// orange in reverse, and the toast goes without fading.
func TestBypassWithoutManyColours(t *testing.T) {
	paintIn(t, termenv.ANSI)
	m, c := frameModel(t, nil)
	m.setMode(permission.Full)
	m.running, m.agentTurn, m.turnStart = true, true, c.now()
	border := boxBorder(m)
	c.add(time.Second)
	m.Update(tickMsg(c.now()))
	m.Update(flowMsg{})
	if boxBorder(m) != border || m.flowPhase() != 0 || m.flowing() || m.bp.armed || m.bp.phase != 0 {
		t.Fatal("the border moves, or its timer runs, without many colours")
	}
	if !strings.Contains(border, "\x1b[33m") {
		t.Fatalf("the border is not solid orange: %q", border)
	}
	if bar := m.statusBar(); !strings.Contains(bar, "7;33mBYPASS") {
		t.Fatalf("the pill: %q", bar)
	}
	m.bp.pulseAt = c.now()
	if m.pillLift() != 0 {
		t.Fatal("the pill brightens without many colours")
	}
	c.t = m.bp.toastAt.Add(toastFor - time.Millisecond)
	if m.toastStep() != 0 {
		t.Fatal("the toast shows for its time")
	}
	c.add(2 * time.Millisecond)
	if m.toastStep() != -1 || m.toastLine(140) != "" {
		t.Fatal("the toast fades without many colours")
	}
}

// runBypass runs one turn in Bypass, headless, whose model makes calls.
func runBypass(t *testing.T, calls ...[2]string) *agent.Agent {
	t.Helper()
	srv := callsServer(calls...)
	t.Cleanup(srv.Close)
	root := t.TempDir()
	a := agent.New(agent.Config{
		Root: root, Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: filepath.Join(t.TempDir(), "tmp"), MemDir: t.TempDir(),
	}, &runsUI{})
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(log.Close) // Windows removes no file still open
	a.SetLog(log)
	if err := a.Run(context.Background(), "push it"); err != nil {
		t.Fatal(err)
	}
	return a
}

// shell is a run_shell_command call for callsServer.
func shell(command string) [2]string {
	b, _ := json.Marshal(map[string]string{"command": command})
	return [2]string{"run_shell_command", string(b)}
}

// The status bar's BYPASS is dark text on a fill from orange to pink, and
// beside the usual hint it counts the calls that ran unasked this session.
// Each new one brightens the pill once, for a moment. ASK and AUTO stay
// as they were.
func TestBypassPillCountsAndBrightens(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	a := runBypass(t, shell("false && git push origin main"), shell("true"))
	if a.UnaskedCalls() != 1 {
		t.Fatalf("%d unasked", a.UnaskedCalls())
	}
	m, c := frameModel(t, a)
	bar := m.statusBar()
	if !strings.Contains(ansi.Strip(bar), " BYPASS ") || !hasRGB(bar, kyroOrange) || !hasRGB(bar, kyroPink) || hasRGB(bar, kyroRed) {
		t.Fatalf("the pill: %q", bar)
	}
	if !hasRGB(bar, cPillFullFG.Dark.TrueColor) {
		t.Fatal("the pill's text is the full pill's foreground")
	}
	if !strings.Contains(ansi.Strip(bar), "1 unasked · ") {
		t.Fatalf("the count: %q", ansi.Strip(bar))
	}
	m.bp.seen = 0 // as if the call ran after the screen last looked
	m.noteUnasked()
	if m.pillLift() <= 0 || !m.bpMoving() {
		t.Fatal("a call that ran unasked brightens the pill")
	}
	if bright := m.statusBar(); hasRGB(bright, kyroOrange) {
		t.Fatal("the pill is brighter than its colours")
	}
	c.add(pulseFor)
	if m.pillLift() != 0 || !hasRGB(m.statusBar(), kyroOrange) {
		t.Fatal("once, for a moment")
	}
	m.noteUnasked()
	if m.pillLift() != 0 {
		t.Fatal("brightened again with no new call")
	}
	for mode, pill := range map[permission.Mode]string{permission.Ask: pillAsk.Render("ASK"), permission.Auto: pillAuto.Render("AUTO")} {
		m.a.SetMode(mode)
		if bar := m.statusBar(); !strings.Contains(bar, pill) || strings.Contains(bar, "unasked") {
			t.Errorf("%v: %q", mode, ansi.Strip(bar))
		}
	}
}

// Turning Bypass on shows a toast just above the message box, at its
// right, for about four seconds; then it fades through dimmer colours and
// goes. The conversation keeps one faint line, and turning it off keeps
// another, with no toast. Neither the red box nor the welcome screen's red
// line is there any more.
func TestBypassToastAndFaintLines(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	m, c := frameModel(t, nil)
	printed := func() string {
		var out []string
		for _, b := range m.printed {
			out = append(out, ansi.Strip(b(140)))
		}
		return strings.Join(out, "\n")
	}
	before := len(m.printed)
	m.setMode(permission.Full)
	if len(m.printed) != before+1 || ansi.Strip(m.printed[before](140)) != " · Bypass on" || !strings.Contains(m.printed[before](140), sFaint.Render("· Bypass on")) {
		t.Fatalf("one faint line: %q", printed())
	}
	toast := func() string {
		rows := strings.Split(m.bottomArea(), "\n")
		for i, r := range rows {
			if strings.Contains(r, "◆") && i+1 < len(rows) && strings.Contains(rows[i+1], "╭") {
				return r
			}
		}
		return ""
	}
	got := toast()
	if s := ansi.Strip(got); !strings.HasSuffix(s, " ◆ Bypass on · this session · tools run unasked ") || cellWidth(s) != 139 {
		t.Fatalf("the toast at the right, above the box: %q", s)
	}
	if !hasRGB(got, cText.Dark.TrueColor) || !hasRGB(got, cUltraBG.Dark.TrueColor) || !m.bpMoving() {
		t.Fatalf("the toast's colours: %q", got)
	}
	c.add(toastFor - 100*time.Millisecond)
	if toast() != got {
		t.Fatal("it stays about four seconds")
	}
	steps := []struct {
		fg   string
		fill bool
	}{{cDim.Dark.TrueColor, true}, {cFaint.Dark.TrueColor, true}, {cFaint.Dark.TrueColor, false}}
	for i, s := range steps {
		c.t = m.bp.toastAt.Add(toastFor + time.Duration(i)*toastFadeAt + 10*time.Millisecond)
		got := toast()
		if !strings.Contains(ansi.Strip(got), "Bypass on") || !hasRGB(got, s.fg) || hasRGB(got, cUltraBG.Dark.TrueColor) != s.fill || hasRGB(got, cText.Dark.TrueColor) {
			t.Fatalf("fade step %d: %q", i+1, got)
		}
	}
	c.t = m.bp.toastAt.Add(toastFor + toastSteps*toastFadeAt + 10*time.Millisecond)
	if toast() != "" || m.bpMoving() {
		t.Fatal("the toast goes")
	}
	m.setMode(permission.Ask)
	if all := printed(); !strings.HasSuffix(all, " · Bypass on\n · Bypass off") || m.toastLine(140) != "" {
		t.Fatalf("turning it off: %q", all)
	}
	if all := printed(); strings.Contains(all, "BYPASS PERMISSIONS") || strings.Contains(all, "Decided") {
		t.Fatalf("the old box: %q", all)
	}
	m.a.SetMode(permission.Full)
	if w := ansi.Strip(m.welcome(100, 12)); strings.Contains(w, "Bypass") {
		t.Fatalf("the welcome screen's line: %q", w)
	}
}

// The mode's name in the header is drawn in Bypass's colours, not red;
// the other modes keep theirs.
func TestHeaderModeWordInTheGradient(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	m, _ := frameModel(t, nil)
	m.a.SetMode(permission.Full)
	for _, tall := range []bool{true, false} {
		h, _ := m.viewHeader(140, tall)
		if !strings.Contains(ansi.Strip(h), "Bypass") || !hasRGB(h, kyroOrange) || hasRGB(h, kyroRed) {
			t.Errorf("tall %v: %q", tall, h)
		}
	}
	if h := m.header(140); !strings.Contains(ansi.Strip(h), "Bypass") || !hasRGB(h, kyroOrange) {
		t.Errorf("the start screen: %q", h)
	}
	m.a.SetMode(permission.Auto)
	if h, _ := m.viewHeader(140, true); hasRGB(h, kyroOrange) {
		t.Error("Auto in orange")
	}
}

// iconAt is the column a tool row's icon is in, by the row as shown.
func iconAt(row, icon string) int {
	s := ansi.Strip(strings.SplitN(row, "\n", 2)[0])
	return cellWidth(s[:strings.Index(s, icon)])
}

// A risky call's row has a ⚑ in its first column and a space after it,
// orange, and in the pill's colours when it ran unasked; flagged and plain
// rows line up, the icon in the third column.
// Its chips end the line: UNASKED first in Bypass, then each danger flag in
// its order, each named once, the same in every mode.
func TestToolRowFlagsAndChips(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	plain := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "go test ./...", Display: "exit 0"}
	risky := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "rm -rf build && git push origin main", Display: "exit 0", Flags: []string{"delete", "leave"}}
	unasked := risky
	unasked.Unasked = true
	p, r, u := renderToolEnd(plain, 120, false), renderToolEnd(risky, 120, false), renderToolEnd(unasked, 120, false)
	if strings.Contains(p, "⚑") || strings.Contains(p, "UNASKED") || strings.Contains(p, "DELETES") {
		t.Fatalf("a plain row: %q", ansi.Strip(p))
	}
	if iconAt(p, "$") != 2 || iconAt(r, "$") != 2 || iconAt(u, "$") != 2 || iconAt(r, "⚑") != 0 || !strings.HasPrefix(ansi.Strip(r), "⚑ $") || !strings.HasPrefix(ansi.Strip(p), "  $") {
		t.Fatalf("the rows do not line up:\n%s\n%s\n%s", ansi.Strip(p), ansi.Strip(r), ansi.Strip(u))
	}
	rs, us := ansi.Strip(r), ansi.Strip(u)
	if !strings.HasSuffix(rs, "  ▏DELETES▕ ▏SENDS OUT▕") || strings.Contains(rs, "UNASKED") {
		t.Fatalf("Ask and Auto: %q", rs)
	}
	if !strings.HasSuffix(us, "   UNASKED  ▏DELETES▕ ▏SENDS OUT▕") {
		t.Fatalf("Bypass: %q", us)
	}
	mark := func(s string) string { return s[:strings.Index(s, "⚑")+len("⚑")] }
	if !hasRGB(mark(r), kyroOrange) {
		t.Fatalf("the ⚑ is orange: %q", mark(r))
	}
	if !hasRGB(mark(u), blend(kyroOrange, kyroPink, 0.5)) || hasRGB(mark(u), kyroOrange) {
		t.Fatalf("the ⚑ of an unasked call is in the pill's colours: %q", mark(u))
	}
	if !hasRGB(u, kyroPurple) || !hasRGB(u, cPillFullFG.Dark.TrueColor) {
		t.Fatal("UNASKED is dark text on purple")
	}
	if !hasRGB(r, blend(kyroOrange, cText.Dark.TrueColor, 0.35)) {
		t.Fatal("a flag's text is light orange")
	}
	for _, f := range permission.FlagOrder {
		e := plain
		e.Flags = []string{string(f)}
		if row := ansi.Strip(renderToolEnd(e, 120, false)); !strings.HasSuffix(row, "▏"+permission.FlagLabel(f)+"▕") || !strings.Contains(row, "⚑") {
			t.Errorf("%s: %q", f, row)
		}
	}
	// A narrow row cuts its summary, never a chip; a long summary too.
	long := unasked
	long.Summary = strings.Repeat("rm -rf build/cache ", 12)
	for _, w := range []int{60, 80, 120} {
		row := ansi.Strip(renderToolEnd(long, w, false))
		if !strings.HasSuffix(row, "UNASKED  ▏DELETES▕ ▏SENDS OUT▕") || cellWidth(row) > w-1 {
			t.Errorf("%d wide: %q", w, row)
		}
	}
	// A helper's row lines up the same way.
	sub, plainSub := risky, plain
	sub.Sub, plainSub.Sub = "builder", "builder"
	if s, ps := ansi.Strip(renderToolEnd(sub, 120, false)), ansi.Strip(renderToolEnd(plainSub, 120, false)); !strings.HasPrefix(s, "⚑ │ builder $") || !strings.HasPrefix(ps, "  │ builder $") {
		t.Fatalf("a helper's rows:\n%q\n%q", s, ps)
	}
	// So does the row of a call still running.
	m, _ := frameModel(t, nil)
	m.running = true
	var live [2]string
	for i, e := range []agent.Event{plain, unasked} {
		e.Kind = agent.EvToolStart
		m.onEvent(e)
		live[i] = strings.SplitN(ansi.Strip(m.liveArea(120)), "\n", 2)[0]
	}
	if cellsBefore(live[0], "Shell") != cellsBefore(live[1], "Shell") || !strings.HasPrefix(live[1], "⚑ ") || !strings.HasPrefix(live[0], "  ") || cellsBefore(live[1], "Shell") != 4 {
		t.Fatalf("the running rows:\n%q\n%q", live[0], live[1])
	}
}

// sgrCells are the colours each printed cell of s is drawn in, read from
// the SGR codes s emits: foreground and background as #rrggbb ("" where s
// set none).
func sgrCells(s string) [][2]string {
	var out [][2]string
	fg, bg := "", ""
	index := func(v string) string {
		n, _ := strconv.Atoi(v)
		r, g, b, _ := ansi.IndexedColor(n).RGBA()
		return fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
	}
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], "\x1b[") {
			end := strings.IndexByte(s[i:], 'm')
			ps := strings.Split(s[i+2:i+end], ";")
			for k := 0; k < len(ps); k++ {
				switch {
				case ps[k] == "0" || ps[k] == "":
					fg, bg = "", ""
				case ps[k] == "39":
					fg = ""
				case ps[k] == "49":
					bg = ""
				case (ps[k] == "38" || ps[k] == "48") && k+1 < len(ps) && ps[k+1] == "5" && k+2 < len(ps):
					c := index(ps[k+2])
					if ps[k] == "38" {
						fg = c
					} else {
						bg = c
					}
					k += 2
				case (ps[k] == "38" || ps[k] == "48") && k+1 < len(ps) && ps[k+1] == "2" && k+4 < len(ps):
					r, _ := strconv.Atoi(ps[k+2])
					g, _ := strconv.Atoi(ps[k+3])
					b, _ := strconv.Atoi(ps[k+4])
					c := fmt.Sprintf("#%02X%02X%02X", r, g, b)
					if ps[k] == "38" {
						fg = c
					} else {
						bg = c
					}
					k += 4
				}
			}
			i += end + 1
			continue
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		out = append(out, [2]string{fg, bg})
		i += n
	}
	return out
}

// Text on Bypass's fills reads at 4.5:1 or better in every built-in theme,
// light and dark, in true colour and with 256 colours: each cell of the
// pill, at rest and brightened, and the UNASKED chip, as the codes they
// emit draw them.
func TestTextOnBypassFillsReads(t *testing.T) {
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
		applyTheme(builtinThemes[0])
	})
	for _, th := range builtinThemes {
		for _, p := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256} {
			for _, d := range []bool{false, true} {
				lipgloss.SetColorProfile(p)
				lipgloss.SetHasDarkBackground(d)
				applyTheme(th)
				draws := map[string]string{"UNASKED": unaskedChip()}
				for _, lift := range []float64{0, 0.2, 0.4} {
					draws[fmt.Sprint("pill ", lift)] = bypassPill(lift)
				}
				for what, s := range draws {
					cells := sgrCells(s)
					if len(cells) == 0 {
						t.Fatalf("%s: nothing drawn", what)
					}
					for i, c := range cells {
						if c[0] == "" || c[1] == "" {
							t.Errorf("%s %v dark %v %s cell %d: no colours in %q", th.Name, p, d, what, i, s)
							continue
						}
						if k := contrast(c[0], c[1]); k < 4.5 {
							t.Errorf("%s %v dark %v %s cell %d: %s on %s is %.2f:1", th.Name, p, d, what, i, c[0], c[1], k)
						}
					}
				}
			}
		}
	}
}

// Without many colours the chips are solid: orange and purple in reverse.
func TestChipsWithoutManyColours(t *testing.T) {
	paintIn(t, termenv.ANSI)
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "rm -rf build", Flags: []string{"delete"}, Unasked: true}
	row := renderToolEnd(e, 120, false)
	if !strings.Contains(ansi.Strip(row), " UNASKED   DELETES ") || strings.Contains(row, "▏") || strings.Contains(row, "38;2") {
		t.Fatalf("%q", row)
	}
}

// A helper's calls show their ⚑ and chips in the work view, its plain rows
// lined up with them; the output view (ctrl+o) shows the call's too.
func TestWorkAndOutputViewsShowTheFlags(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	srv := callsServer(
		[2]string{"agent", `{"role":"explorer","task":"find where the branch goes"}`},
		shell("true || git push origin main"),
		shell("true"),
	)
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: filepath.Join(t.TempDir(), "tmp"), MemDir: t.TempDir(),
	}, &runsUI{})
	a.SetSubagents(1)
	if err := a.Run(context.Background(), "find it"); err != nil {
		t.Fatal(err)
	}
	m, _ := frameModel(t, a)
	runs := a.Runs()
	if len(runs) != 1 {
		t.Fatalf("runs %+v", runs)
	}
	var push, plain string
	for _, l := range m.agentDetail(runs[0], 110) {
		switch s := ansi.Strip(l); {
		case strings.Contains(s, "git push"):
			push = l
		case strings.Contains(s, "Shell") && strings.Contains(s, "true"):
			plain = l
		}
	}
	ps, ls := ansi.Strip(push), ansi.Strip(plain)
	if push == "" || plain == "" {
		var all []string
		for _, l := range m.agentDetail(runs[0], 110) {
			all = append(all, ansi.Strip(l))
		}
		t.Fatalf("the work view:\n%s", strings.Join(all, "\n"))
	}
	if !strings.HasPrefix(ps, "⚑ ") || !strings.HasSuffix(ps, " UNASKED  ▏SENDS OUT▕") || !strings.HasPrefix(ls, "  ") || strings.Contains(ls, "UNASKED") {
		t.Fatalf("the work view:\n%q\n%q", ps, ls)
	}
	if iconAt(push, "$") != iconAt(plain, "$") {
		t.Fatalf("the rows do not line up:\n%s\n%s", ps, ls)
	}
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "true || git push origin main", Display: "exit 0", Flags: []string{"leave"}, Unasked: true}
	head := ansi.Strip(outputHead(&e, 0, 1, 140))
	if !strings.HasPrefix(head, "⚑ Shell") || !strings.Contains(head, " UNASKED  ▏SENDS OUT▕") || !strings.Contains(head, "1 of 1") || cellWidth(head) > 140 {
		t.Fatalf("the output view: %q", head)
	}
	e.Flags, e.Unasked = nil, false
	if head := ansi.Strip(outputHead(&e, 0, 1, 140)); !strings.HasPrefix(head, "  Shell") {
		t.Fatalf("a plain call in the output view: %q", head)
	}
}

// On a narrow window a call's chips are never dropped: the summary gives
// way first, and where even the icon and the label leave them no room
// they go on a row of their own. All three show in every view, the
// conversation, a helper's row, the running row, the work view and the
// output view, and no line is wider than the window.
func TestChipsNeverDroppedOnNarrowWindows(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	const cmd = "true || rm -rf build || git push origin main --tags --verbose"
	srv := callsServer([2]string{"agent", `{"role":"explorer","task":"look"}`}, shell(cmd))
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: filepath.Join(t.TempDir(), "tmp"), MemDir: t.TempDir(),
	}, &runsUI{})
	a.SetSubagents(1)
	if err := a.Run(context.Background(), "look"); err != nil {
		t.Fatal(err)
	}
	runs := a.Runs()
	if len(runs) != 1 {
		t.Fatalf("runs %+v", runs)
	}
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: cmd, Display: "exit 0", Flags: []string{"delete", "leave"}, Unasked: true}
	sub := e
	sub.Sub = "explorer"
	for _, w := range []int{40, 50, 60} {
		m, _ := frameModel(t, a)
		m.running = true
		start := e
		start.Kind = agent.EvToolStart
		m.onEvent(start)
		views := map[string]string{
			"conversation": renderToolEnd(e, w, false),
			"helper":       renderToolEnd(sub, w, false),
			"running":      strings.TrimRight(m.liveArea(w), "\n"),
			"output":       outputHead(&e, 0, 1, w),
		}
		var work []string
		for _, l := range m.agentDetail(runs[0], w) {
			if strings.Contains(ansi.Strip(l), "UNASKED") || strings.Contains(ansi.Strip(l), "rm -rf") || strings.Contains(ansi.Strip(l), "SENDS OUT") {
				work = append(work, l)
			}
		}
		views["work"] = strings.Join(work, "\n")
		for name, v := range views {
			plain := ansi.Strip(v)
			for _, chip := range []string{"UNASKED", "DELETES", "SENDS OUT"} {
				if strings.Count(plain, chip) != 1 {
					t.Errorf("%d columns, %s: %s shows %d times:\n%s", w, name, chip, strings.Count(plain, chip), plain)
				}
			}
			for _, l := range strings.Split(v, "\n") {
				if cellWidth(l) > w {
					t.Errorf("%d columns, %s: a line %d wide: %q", w, name, cellWidth(l), ansi.Strip(l))
				}
			}
		}
	}
}

// A reopened session shows its risky calls under their turn with the same
// ⚑ and chips as when they ran, from what the session log kept.
func TestReopenedSessionShowsTheSameChips(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	a := runBypass(t, shell("false && git push origin main"), shell("true"))
	path := a.LogPath()
	msgs, err := session.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	b := agent.New(agent.Config{Root: t.TempDir(), Mode: permission.Ask}, NewBridge())
	b.LoadMessages(msgs)
	log, err := session.Append(path)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	b.SetLog(log)
	m, _ := frameModel(t, b)
	h := m.reopenedHistory()
	if h == nil {
		t.Fatal("no history")
	}
	out := ansi.Strip(h(120))
	var row string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "git push") {
			row = l
		}
	}
	live := ansi.Strip(renderToolEnd(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "false && git push origin main", Flags: []string{"leave"}, Unasked: true}, 120, false))
	if row != live || !strings.Contains(out, "2 tool calls") || strings.Count(out, "⚑") != 1 {
		t.Fatalf("reopened:\n%s\nwant the row %q", out, live)
	}
}

// reopenedRows is the session log at path reopened in a fresh agent, as
// /resume does: its history at 120 columns, without colours.
func reopenedRows(t *testing.T, path string) string {
	t.Helper()
	msgs, err := session.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	b := agent.New(agent.Config{Root: t.TempDir(), Mode: permission.Ask}, NewBridge())
	b.LoadMessages(msgs)
	log, err := session.Append(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(log.Close)
	b.SetLog(log)
	m, _ := frameModel(t, b)
	h := m.reopenedHistory()
	if h == nil {
		t.Fatal("no history")
	}
	return ansi.Strip(h(120))
}

// liveRow is how the risky push of these tests draws while it runs in
// Bypass.
func liveRow() string {
	return ansi.Strip(renderToolEnd(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "false && git push origin main", Flags: []string{"leave"}, Unasked: true}, 120, false))
}

// oneIDServer answers each request with the next call, every one under the
// same id, as a server that numbers each reply's calls from 1 does; or,
// with text set, written as text, so Kyro gives each its own id.
func oneIDServer(text bool, commands ...string) *httptest.Server {
	var mu sync.Mutex
	n := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		i := n
		n++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case i < len(commands) && text:
			body, _ := json.Marshal("<tool_call>\n<function=run_shell_command>\n<parameter=command>\n" + commands[i] + "\n</parameter>\n</function>\n</tool_call>")
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\n", body)
		case i < len(commands):
			b, _ := json.Marshal(map[string]string{"command": commands[i]})
			args, _ := json.Marshal(string(b))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"run_shell_command\",\"arguments\":%s}}]}}]}\n\n", args)
		default:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
}

// Calls in two replies under one id: a reopened session never puts the
// risky call's chips on the plain one. Where the server gives the same id
// to both, which had them is not known and neither row is drawn; where
// Kyro makes the ids, for calls written as text, each has its own, and
// only the risky row shows its ⚑ and chips, as it did live.
func TestRepeatedCallIDsMarkOnlyTheirOwnRow(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	for _, text := range []bool{false, true} {
		srv := oneIDServer(text, "false && git push origin main", "echo hello")
		a := agent.New(agent.Config{
			Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
			Mode: permission.Full, Headless: true, System: "s", TmpDir: filepath.Join(t.TempDir(), "tmp"), MemDir: t.TempDir(),
		}, &runsUI{})
		log, _ := session.New(t.TempDir())
		t.Cleanup(log.Close)
		a.SetLog(log)
		if err := a.Run(context.Background(), "push it"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		out := reopenedRows(t, a.LogPath())
		if strings.Contains(out, "echo hello") || !strings.Contains(out, "2 tool calls") {
			t.Fatalf("text %v: the plain call has chips:\n%s", text, out)
		}
		marked := strings.Count(out, "⚑")
		if !text && marked != 0 {
			t.Fatalf("one id for two calls is drawn:\n%s", out)
		}
		if text && (marked != 1 || !strings.Contains(out, liveRow())) {
			t.Fatalf("the risky call written as text:\n%s\nwant the row %q", out, liveRow())
		}
	}
}

// A forked session goes on in a log of its own, which keeps the marks of
// the calls the fork holds: reopened, it draws them as they ran.
func TestForkedSessionReopensWithTheSameChips(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	a := runBypass(t, shell("false && git push origin main"), shell("true"))
	msgs, keep, err := a.ForkPoint(len(a.Turns()))
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fresh.Close)
	a.SetLog(fresh)
	a.Fork(msgs, keep)
	if a.UnaskedCalls() != 1 {
		t.Fatalf("the fork counts %d unasked", a.UnaskedCalls())
	}
	out := reopenedRows(t, fresh.Path)
	var row string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "git push") {
			row = l
		}
	}
	if row != liveRow() || strings.Count(out, "⚑") != 1 || !strings.Contains(out, "2 tool calls") {
		t.Fatalf("the fork reopened:\n%s\nwant the row %q", out, liveRow())
	}
}

// The unasked count is the conversation's: /new starts it at none, and a
// reopened session counts what its log kept, without brightening the pill
// for calls that ran before.
func TestUnaskedCountFollowsTheConversation(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	a := runBypass(t, shell("false && git push origin main"), shell("true"))
	m, _ := frameModel(t, a)
	if a.UnaskedCalls() != 1 || !strings.Contains(ansi.Strip(m.statusBar()), "1 unasked · ") {
		t.Fatalf("before /new: %d", a.UnaskedCalls())
	}
	m.newConversation()
	m.Update(tickMsg(time.Now()))
	if a.UnaskedCalls() != 0 || strings.Contains(ansi.Strip(m.statusBar()), "unasked") || m.pillLift() != 0 {
		t.Fatalf("after /new: %d, %q", a.UnaskedCalls(), ansi.Strip(m.statusBar()))
	}

	two := runBypass(t, shell("false && git push origin main"), shell("false && git push origin dev"), shell("true"))
	path := two.LogPath()
	msgs, err := session.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	b := agent.New(agent.Config{Root: t.TempDir(), Mode: permission.Full}, NewBridge())
	log, err := session.Append(path)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	b.SetLog(log)
	b.LoadMessages(msgs) // as /resume and kyro -c reopen it
	r, _ := frameModel(t, b)
	r.Update(tickMsg(time.Now()))
	if b.UnaskedCalls() != 2 || !strings.Contains(ansi.Strip(r.statusBar()), "2 unasked · ") || !r.bp.pulseAt.IsZero() || r.pillLift() != 0 {
		t.Fatalf("reopened: %d, %q, pulse %v", b.UnaskedCalls(), ansi.Strip(r.statusBar()), r.bp.pulseAt)
	}
	// /resume on a screen already open takes in the reopened count too.
	r.bp.seen = 0
	r.clearConversation()
	r.Update(tickMsg(time.Now()))
	if !r.bp.pulseAt.IsZero() {
		t.Fatal("the pill brightened for calls of the reopened session")
	}
}

// Shift+Tab into Bypass with a permission box open approves that call, as
// a yes, and a faint line says so. A box Bypass would still ask (Kyro's own
// files) stays open, a question or plan box keeps the mode as it is, and
// Shift+Tab out of Bypass approves nothing.
func TestShiftTabWithABoxOpen(t *testing.T) {
	m, c := holdModel(t)
	m.a.SetMode(permission.Auto)
	reply := openPush(m, c)
	c.add(3 * time.Second)
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	select {
	case ans := <-reply:
		if !ans.Allow || ans.Always {
			t.Fatalf("answered %+v", ans)
		}
	default:
		t.Fatal("the call waiting is not approved")
	}
	if m.a.Mode() != permission.Full || m.perm != nil {
		t.Fatalf("mode %v, box %v", m.a.Mode(), m.perm != nil)
	}
	if last := ansi.Strip(m.printed[len(m.printed)-1](160)); last != " · Bypass approved the call waiting: Shell git push" {
		t.Fatalf("the line: %q", last)
	}

	// Kyro's own file: asked in Bypass too, so it waits for the user.
	m.a.SetMode(permission.Auto)
	own := make(chan agent.PermissionAnswer, 1)
	m.Update(permMsg{req: agent.PermissionRequest{Tool: "write_file", Summary: ".kyro/settings.json", Args: map[string]any{"file_path": ".kyro/settings.json", "content": "{}"}}, reply: own})
	m.perm.shown = c.now()
	c.add(3 * time.Second)
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.a.Mode() != permission.Full || m.perm == nil || len(own) != 0 {
		t.Fatalf("Kyro's own file: mode %v, box %v, answered %d", m.a.Mode(), m.perm != nil, len(own))
	}
	// Out of Bypass: nothing approved.
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.a.Mode() != permission.Ask || m.perm == nil || len(own) != 0 {
		t.Fatalf("leaving Bypass: mode %v, box %v, answered %d", m.a.Mode(), m.perm != nil, len(own))
	}
	m.answerPerm(agent.PermissionAnswer{})

	// A question waits with the mode as it is.
	ar := make(chan string, 1)
	m.Update(askMsg{q: toolsQuestion("Plan", "Approve?"), reply: ar})
	m.ask.shown = c.now()
	c.add(3 * time.Second)
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.a.Mode() != permission.Ask || m.ask == nil || len(ar) != 0 {
		t.Fatalf("a question box: mode %v, box %v", m.a.Mode(), m.ask != nil)
	}
}

// /settings offers Ask and Auto as the default mode, with a line saying
// Bypass is for one session; a mode of bypass on file reads as Ask.
func TestDefaultModeNeverBypass(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(80, 30))
	for _, saved := range []string{"ask", "auto", "bypass"} {
		m.o.Settings.Mode = saved
		m.configItem("mode")
		var labels []string
		for _, it := range m.pick.items {
			labels = append(labels, it.Label)
		}
		if strings.Join(labels, ",") != "Ask,Auto" {
			t.Fatalf("%s: %q", saved, labels)
		}
		view := strings.Join(strings.Fields(ansi.Strip(m.viewPicker())), " ")
		if !strings.Contains(view, "Bypass is for one session at a time: Shift+Tab or /mode bypass.") {
			t.Fatalf("%s: %q", saved, view)
		}
	}
	if modeLabel("bypass") != "Ask" || modeLabel("full") != "Ask" || modeLabel("auto") != "Auto" {
		t.Fatal(modeLabel("bypass"))
	}
}

// The first start's mode picker keeps a session started in Bypass in
// Bypass: the pick is saved as the default for the sessions to come. From
// Ask or Auto the pick is used now and saved, as before.
func TestFirstModePickerKeepsBypass(t *testing.T) {
	for _, from := range []permission.Mode{permission.Full, permission.Ask, permission.Auto} {
		m := memoryModel(t)
		m.Update(teaSize(80, 30))
		m.a.SetMode(from)
		var saved []permission.Mode
		m.o.SaveMode = func(md permission.Mode) { saved = append(saved, md) }
		m.firstModePicker()
		if m.pick == nil {
			t.Fatal("no picker")
		}
		pick := m.pick
		for i, it := range pick.items {
			if it.Value.(permission.Mode) == permission.Auto {
				pick.sel = i
			}
		}
		pick.onPick(pick.items[pick.sel])
		want := permission.Auto
		if from == permission.Full {
			want = permission.Full
		}
		if m.a.Mode() != want || len(saved) != 1 || saved[0] != permission.Auto {
			t.Fatalf("from %v: mode %v, saved %v", from, m.a.Mode(), saved)
		}
	}
}

// toolsQuestion is a question box with one choice.
func toolsQuestion(header, text string) tools.Question {
	return tools.Question{Header: header, Text: text, Options: []string{"Approve"}, Recommended: -1}
}
