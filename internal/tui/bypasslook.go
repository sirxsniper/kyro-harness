package tui

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// The look of Bypass, the "living frame": the message box's border runs
// orange to pink to purple and back to orange, flowing slowly while a turn
// runs and holding still while Kyro waits; the prompt mark is », the
// status bar's pill is BYPASS on an orange to pink fill that brightens
// once each time a call runs unasked, beside a count of them; turning it
// on shows a toast above the message box that fades, and leaves one faint
// line in the conversation; a call that ran unasked carries an UNASKED
// chip. Every colour comes from the theme's orange, pink and purple, with
// the full pill's foreground for text on a fill. Without true colour or
// 256 colours the colours are solid and nothing moves.
//
// The danger flags are drawn here too: a chip naming each risky kind the
// permission check found in a call (DELETES, SENDS OUT...), in every mode,
// and a ⚑ before the call's icon.

const (
	flowStep    = 130 * time.Millisecond // the border moves one cell this often (flowEvery)
	flowSSH     = 400 * time.Millisecond // and this often over SSH
	pulseFor    = 600 * time.Millisecond // the pill's brightening after a call runs unasked
	toastFor    = 4 * time.Second        // the toast stays this long before it fades
	toastFadeAt = 300 * time.Millisecond // each step of its fade
	toastSteps  = 3                      // dimmer, fainter, then without its fill
	flowShades  = 24                     // colours in the border's loop
)

// toastText is what the toast says as Bypass turns on.
const toastText = "◆ Bypass on · this session · tools run unasked"

// bypassExtra is the screen's state for Bypass: when the toast and the
// pill's last brightening began, and how many unasked calls it has seen.
type bypassExtra struct {
	toastAt time.Time // when Bypass turned on and its toast showed (zero: none)
	pulseAt time.Time // when a call last ran unasked
	seen    int       // the unasked calls counted so far
	pal     *flowPalette
	solid   *flowPalette                   // the border's one colour without many colours, and
	solidOf lipgloss.CompleteAdaptiveColor // the orange it was made from
	now     func() time.Time               // the clock (time.Now when nil)
	// phase is how many cells the border has flowed: one for each step of
	// its own timer while it flows, held while it does not, never back.
	phase int
	armed bool // a step of the border's timer is on its way
}

// flowMsg is a step of the border's own timer (flowOn).
type flowMsg struct{}

// flowEvery is how often the border moves a cell: flowStep, or flowSSH
// over SSH, where every redraw crosses the network.
func flowEvery() time.Duration {
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return flowSSH
	}
	return flowStep
}

// flowOn arms the border's timer when the border flows and no step is on
// its way: at most one ever is, and none while it holds still.
func (m *model) flowOn() tea.Cmd {
	if m.bp.armed || !m.flowing() {
		return nil
	}
	m.bp.armed = true
	return tea.Tick(flowEvery(), func(time.Time) tea.Msg { return flowMsg{} })
}

// onFlow takes a step of the border's timer: the border moves one cell on
// while it flows, and the timer is armed again; while it holds still,
// nothing moves and the timer stops until it flows again.
func (m *model) onFlow() tea.Cmd {
	m.bp.armed = false
	if !m.flowing() {
		return nil
	}
	m.bp.phase++
	return m.flowOn()
}

func (b *bypassExtra) clock() time.Time {
	if b.now != nil {
		return b.now()
	}
	return time.Now()
}

// bypassMoves reports whether the terminal shows true colour or 256
// colours, where Bypass has its gradients and motion.
func bypassMoves() bool { return manyColours() && motionOK() }

// bypassStops are the theme's orange, pink and purple as this terminal
// shows them.
func bypassStops() [3]string { return [3]string{hexOf(cOrange), hexOf(cPink), hexOf(cPurple)} }

// loopAt is the colour f (0 to 1) of the way round the loop orange, pink,
// purple and back to orange.
func loopAt(stops [3]string, f float64) string {
	f -= float64(int(f))
	if f < 0 {
		f++
	}
	seg := f * 3
	i := int(seg)
	return blend(stops[i%3], stops[(i+1)%3], seg-float64(i))
}

// flowPalette is the border's loop in flowShades styles, worked out once
// for the theme and the terminal.
type flowPalette struct {
	key    string
	styles []lipgloss.Style
}

// palette is the border's loop for the colours in use now.
func (b *bypassExtra) palette() *flowPalette {
	stops := bypassStops()
	key := fmt.Sprint(stops, lipgloss.ColorProfile(), lipgloss.HasDarkBackground())
	if b.pal != nil && b.pal.key == key {
		return b.pal
	}
	p := &flowPalette{key: key}
	for i := 0; i < flowShades; i++ {
		p.styles = append(p.styles, lipgloss.NewStyle().Foreground(profileColour(loopAt(stops, float64(i)/flowShades))))
	}
	b.pal = p
	return p
}

// flowPaint colours a box's border cells round the loop: cell i of n, the
// top left corner first and on round clockwise, moved on by phase cells.
type flowPaint struct {
	pal   *flowPalette
	phase int
}

// style is the style of border cell i of n.
func (f *flowPaint) style(i, n int) lipgloss.Style {
	if n <= 0 {
		n = 1
	}
	at := ((i-f.phase)%n + n) % n
	return f.pal.styles[at*len(f.pal.styles)/n]
}

// paintRun draws cells, cell k of them the border's cell from+k of n, a
// run of one colour at a time.
func (f *flowPaint) paintRun(cells []rune, from, n int, backwards bool) string {
	var b strings.Builder
	for k := 0; k < len(cells); {
		idx := func(k int) int {
			if backwards {
				return from + len(cells) - 1 - k
			}
			return from + k
		}
		st := f.style(idx(k), n)
		j := k + 1
		for j < len(cells) && f.style(idx(j), n).GetForeground() == st.GetForeground() {
			j++
		}
		b.WriteString(st.Render(string(cells[k:j])))
		k = j
	}
	return b.String()
}

// flowing reports whether the border flows now: in Bypass, while the
// agent's turn runs and no box waits for the user, on a terminal with
// many colours. It holds still otherwise, so nothing redraws for nothing,
// as the logo does.
func (m *model) flowing() bool {
	return bypassMoves() && m.a.Mode() == permission.Full && m.running && m.agentTurn && m.perm == nil && m.ask == nil && !m.logo.done.After(m.turnStart)
}

// flowPhase is how far the border has moved: a cell for each step of its
// timer while it flowed, held where it stopped, and going on from there.
func (m *model) flowPhase() int {
	if !bypassMoves() {
		return 0
	}
	return m.bp.phase
}

// messageBorder is how the message box's border is painted: round the
// loop in Bypass (nil otherwise).
func (m *model) messageBorder() *flowPaint {
	if m.a.Mode() != permission.Full {
		return nil
	}
	if !bypassMoves() {
		return &flowPaint{pal: m.bp.solidPalette()}
	}
	return &flowPaint{pal: m.bp.palette(), phase: m.flowPhase()}
}

// solidPalette is the border's loop where it has no gradient: orange
// alone, the same palette from one frame to the next, so the message box
// drawn from it is kept (drawMessage).
func (b *bypassExtra) solidPalette() *flowPalette {
	if b.solid == nil || b.solidOf != cOrange {
		b.solid, b.solidOf = &flowPalette{styles: []lipgloss.Style{lipgloss.NewStyle().Foreground(cOrange)}}, cOrange
	}
	return b.solid
}

// promptMark is the mark before the message: » in orange in Bypass, ›
// otherwise.
func (m *model) promptMark() string {
	if m.a.Mode() == permission.Full {
		return lipgloss.NewStyle().Foreground(cOrange).Bold(true).Render("» ")
	}
	return sAccent.Bold(true).Render("› ")
}

// bypassWord is s (the mode's name) bold, in the loop's colours letter by
// letter from orange through pink towards purple; solid orange without many
// colours.
func bypassWord(s string) string {
	if !bypassMoves() {
		return lipgloss.NewStyle().Foreground(cOrange).Bold(true).Render(s)
	}
	stops := bypassStops()
	rs := []rune(s)
	var b strings.Builder
	for i, r := range rs {
		f := 0.0
		if len(rs) > 1 {
			f = 0.62 * float64(i) / float64(len(rs)-1)
		}
		b.WriteString(lipgloss.NewStyle().Foreground(profileColour(loopAt(stops, f))).Bold(true).Render(string(r)))
	}
	return b.String()
}

// pillLift is how much the pill is brightened now: most just after a call
// ran unasked, nothing once pulseFor has passed.
func (m *model) pillLift() float64 {
	if m.bp.pulseAt.IsZero() || !bypassMoves() {
		return 0
	}
	d := m.bp.clock().Sub(m.bp.pulseAt)
	if d < 0 || d >= pulseFor {
		return 0
	}
	return 0.4 * (1 - float64(d)/float64(pulseFor))
}

// bypassPill is the status bar's BYPASS: text on a fill running from
// orange to pink, lifted towards white by lift, each cell's text in the
// full pill's foreground where it reads on that cell (textOnFill); orange
// drawn in reverse without many colours.
func bypassPill(lift float64) string {
	if !bypassMoves() {
		return pillFull.Render("BYPASS")
	}
	text := []rune(" BYPASS ")
	stops := bypassStops()
	var b strings.Builder
	for i, r := range text {
		bg := blend(stops[0], stops[1], float64(i)/float64(len(text)-1))
		if lift > 0 {
			bg = blend(bg, "#FFFFFF", lift)
		}
		b.WriteString(lipgloss.NewStyle().Background(profileColour(bg)).Foreground(textOnFill(bg)).Bold(true).Render(string(r)))
	}
	return b.String()
}

// textOnFill is the colour of text on a fill of fill (#rrggbb, drawn by
// profileColour): the theme's full pill foreground where it reads at 4.5:1
// or better against the fill as this terminal draws it, in true colour or
// as the 256-colour index used; otherwise black or white, whichever reads
// better (16 or 231 with 256 colours).
func textOnFill(fill string) lipgloss.TerminalColor {
	bg := drawnHex(fill)
	if contrastRatio(hexOf(cPillFullFG), bg) >= 4.5 {
		return cPillFullFG
	}
	dark := contrastRatio("#000000", bg) >= contrastRatio("#FFFFFF", bg)
	switch {
	case lipgloss.ColorProfile() == termenv.ANSI256 && dark:
		return lipgloss.Color("16")
	case lipgloss.ColorProfile() == termenv.ANSI256:
		return lipgloss.Color("231")
	case dark:
		return lipgloss.Color("#000000")
	}
	return lipgloss.Color("#FFFFFF")
}

// drawnHex is the #rrggbb hex shows as on this terminal: itself in true
// colour, the colour of the index profileColour picks with 256 colours.
func drawnHex(hex string) string {
	if lipgloss.ColorProfile() != termenv.ANSI256 {
		return hex
	}
	n, err := strconv.Atoi(index256("", hex))
	if err != nil {
		return hex
	}
	r, g, b, _ := ansi.IndexedColor(n).RGBA()
	return fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
}

// contrastRatio is the contrast between two #rrggbb colours, from 1 to 21,
// as WCAG reckons it.
func contrastRatio(a, b string) float64 {
	la, lb := relLuminance(a), relLuminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// relLuminance is a #rrggbb colour's relative luminance (0 black, 1 white).
func relLuminance(hex string) float64 {
	c, ok := rgb(longHex(hex))
	if !ok {
		return 0
	}
	ch := func(v int) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c[0]) + 0.7152*ch(c[1]) + 0.0722*ch(c[2])
}

// noteUnasked takes in the calls that ran unasked since it last looked:
// the pill brightens once for them, and the screen timer runs until it
// has settled.
func (m *model) noteUnasked() tea.Cmd {
	n := m.a.UnaskedCalls()
	if n <= m.bp.seen {
		m.bp.seen = n
		return nil
	}
	m.bp.seen = n
	if m.a.Mode() != permission.Full || !bypassMoves() {
		return nil
	}
	m.bp.pulseAt = m.bp.clock()
	m.statusAt = time.Time{} // the bar shows it at once
	return m.startTick()
}

// unaskedNote is the status bar's count of the calls that ran unasked
// this session, shown in Bypass ("" before the first).
func (m *model) unaskedNote() string {
	if m.a.Mode() != permission.Full {
		return ""
	}
	if n := m.a.UnaskedCalls(); n > 0 {
		return fmt.Sprintf("%d unasked", n)
	}
	return ""
}

// toastStep is how far the toast has gone: 0 while it shows in full, 1 to
// toastSteps as it fades, -1 once it has gone (or there is none).
func (m *model) toastStep() int {
	if m.bp.toastAt.IsZero() {
		return -1
	}
	d := m.bp.clock().Sub(m.bp.toastAt)
	if d < toastFor {
		return 0
	}
	if !bypassMoves() {
		return -1 // no fade: it goes
	}
	if s := 1 + int((d-toastFor)/toastFadeAt); s <= toastSteps {
		return s
	}
	return -1
}

// bpMoving reports whether something of Bypass needs the screen timer:
// the toast still shows, or the pill is brightening.
func (m *model) bpMoving() bool {
	return m.toastStep() >= 0 || m.pillLift() > 0
}

// toastLine is the toast at width w, right-aligned above the message box
// ("" when it has gone): text on a fill of the theme's ultra colour, the
// text dimmer and fainter as it fades, and without its fill at the last
// step.
func (m *model) toastLine(w int) string {
	step := m.toastStep()
	if step < 0 || m.a.Mode() != permission.Full {
		return ""
	}
	text := " " + toastText + " "
	if cellWidth(text) > w-2 {
		text = " " + truncate(toastText, max(w-4, 8)) + " "
	}
	mark, rest, _ := strings.Cut(text, "◆")
	fg, markFG := cText, cOrange
	var bg lipgloss.TerminalColor = cUltraBG
	switch step {
	case 1:
		fg, markFG = cDim, cDim
	case 2:
		fg, markFG = cFaint, cFaint
	case 3:
		fg, markFG, bg = cFaint, cFaint, nil
	}
	st := lipgloss.NewStyle().Foreground(fg)
	ms := lipgloss.NewStyle().Foreground(markFG)
	if bg != nil {
		st, ms = st.Background(bg), ms.Background(bg)
	}
	if lipgloss.ColorProfile() == termenv.ANSI {
		st, ms = lipgloss.NewStyle().Reverse(true), lipgloss.NewStyle().Foreground(cOrange).Reverse(true)
	}
	drawn := st.Render(mark) + ms.Render("◆") + st.Render(rest)
	return strings.Repeat(" ", max(w-1-cellWidth(text), 0)) + drawn
}

// faintLine is a line Kyro keeps in the conversation for a change of mode:
// "· Bypass on", "· Bypass off".
func faintLine(s string) block {
	return func(int) string { return " " + sFaint.Render("· "+s) }
}

// ---- unasked and danger chips -----------------------------------------------

// unaskedChip is the UNASKED chip: text on the theme's purple, in the full
// pill's foreground where it reads there (textOnFill); purple drawn in
// reverse without many colours.
func unaskedChip() string {
	if lipgloss.ColorProfile() == termenv.ANSI {
		return lipgloss.NewStyle().Foreground(cPurple).Reverse(true).Bold(true).Render(" UNASKED ")
	}
	return lipgloss.NewStyle().Background(cPurple).Foreground(textOnFill(hexOf(cPurple))).Bold(true).Render(" UNASKED ")
}

// flagChip is a danger flag's chip: light orange text on a dark fill
// tinted from the theme's bad and orange colours, with a thin outline at
// each end in a deeper tint; orange drawn in reverse without many colours.
func flagChip(label string) string {
	if !bypassMoves() {
		return lipgloss.NewStyle().Foreground(cOrange).Reverse(true).Bold(true).Render(" " + label + " ")
	}
	base, warm := hexOf(cPanelBG), blend(hexOf(cBad), hexOf(cOrange), 0.5)
	fill := profileColour(blend(base, warm, 0.22))
	edge := profileColour(blend(base, hexOf(cOrange), 0.5))
	text := profileColour(blend(hexOf(cOrange), hexOf(cText), 0.35))
	side := lipgloss.NewStyle().Background(fill).Foreground(edge)
	return side.Render("▏") + lipgloss.NewStyle().Background(fill).Foreground(text).Bold(true).Render(label) + side.Render("▕")
}

// chipParts are a call's chips, UNASKED first when it ran unasked in
// Bypass, then each danger flag in its order, each drawn, with its width.
func chipParts(flags []string, unasked bool) ([]string, []int) {
	var parts []string
	var ws []int
	if unasked {
		parts, ws = append(parts, unaskedChip()), append(ws, len(" UNASKED "))
	}
	for _, f := range flags {
		if l := permission.FlagLabel(permission.Category(f)); l != "" {
			parts, ws = append(parts, flagChip(l)), append(ws, len(l)+2)
		}
	}
	return parts, ws
}

// toolChips are the chips at the end of a call's line: UNASKED first when
// it ran unasked in Bypass, then each danger flag in its order. It gives
// them drawn, a space between each, and their width; "" and 0 for none.
func toolChips(flags []string, unasked bool) (string, int) {
	parts, ws := chipParts(flags, unasked)
	w := 0
	for i, n := range ws {
		if i > 0 {
			w++
		}
		w += n
	}
	return strings.Join(parts, " "), w
}

// chipRows are a call's chips on rows of their own under its line, for a
// window too narrow to hold them beside its icon and label: each row
// starts in the icon's column and holds as many chips as fit in w, so none
// is ever left out.
func chipRows(flags []string, unasked bool, w int) []string {
	parts, ws := chipParts(flags, unasked)
	var rows []string
	row, used := "  ", 2
	for i, p := range parts {
		if used > 2 && used+1+ws[i] > w {
			rows = append(rows, row)
			row, used = "  ", 2
		}
		if used > 2 {
			row, used = row+" ", used+1
		}
		row, used = row+p, used+ws[i]
	}
	if used > 2 {
		rows = append(rows, row)
	}
	return rows
}

// flagMark is the first column of a call's row, a space after it before
// the icon: ⚑ for a call with danger flags or one that ran unasked, else a
// space. It is orange, and in the
// pill's gradient for an unasked call.
func flagMark(flags []string, unasked bool) string {
	risky := unasked
	for _, f := range flags {
		risky = risky || permission.FlagLabel(permission.Category(f)) != ""
	}
	if !risky {
		return " "
	}
	if unasked {
		if !bypassMoves() {
			return lipgloss.NewStyle().Foreground(cPink).Bold(true).Render("⚑")
		}
		stops := bypassStops()
		return lipgloss.NewStyle().Foreground(profileColour(blend(stops[0], stops[1], 0.5))).Bold(true).Render("⚑")
	}
	return lipgloss.NewStyle().Foreground(cOrange).Bold(true).Render("⚑")
}

// withChips is a call's line, at most w wide, with its chips at the end:
// the line is cut from its end to leave them room, its summary giving way
// first, down to its first keep cells (the ⚑, the icon and the label).
// When even those leave the chips no room, the line keeps its words and
// the chips go on rows of their own under it: none is ever dropped.
func withChips(line string, keep, w int, flags []string, unasked bool) string {
	chips, cw := toolChips(flags, unasked)
	if chips == "" {
		return fit(line, w)
	}
	if room := w - cw - 2; room >= keep {
		return clip(line, room) + "  " + chips
	}
	return clip(line, w) + "\n" + strings.Join(chipRows(flags, unasked, w), "\n")
}

// clip is s cut to at most w cells, a … where it was cut, whatever w is
// ("" for none at all).
func clip(s string, w int) string {
	if cellWidth(s) <= w {
		return s
	}
	if w <= 0 {
		return ""
	}
	return cutTo(s, w-1, "") + "…"
}
