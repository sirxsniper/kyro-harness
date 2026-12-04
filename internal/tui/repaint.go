package tui

import (
	"fmt"
	"time"
)

// The full window draws only the rows that changed since the last frame,
// trusting the terminal to still show the others. Whatever breaks that
// trust (a row the terminal drew wider than it was measured, output from
// elsewhere, a terminal's own quirk) would stay on screen, so the screen is
// drawn in full, every row again, when its layout changes: the bottom area
// grows or shrinks, a box opens or closes. While Kyro works it is also drawn
// in full every repaintEvery, quietly: in synchronised output where the
// terminal has it, and rows drawn again as they were look the same.
// ctrl+l draws it in full at once.

// repaintEvery is how often the screen is drawn in full while Kyro works.
const repaintEvery = 10 * time.Second

// paintState is when the screen was last drawn in full, and its layout
// then.
type paintState struct {
	now    bool             // at the next frame (ctrl+l)
	at     time.Time        // when it last was
	layout string           // the bottom area's rows and the box open, at the last frame
	clock  func() time.Time // the clock it reads (time.Now when nil)
}

func (p *paintState) time() time.Time {
	if p.clock != nil {
		return p.clock()
	}
	return time.Now()
}

// paintDue reports whether the frame being drawn is drawn in full: ctrl+l
// asked for it, the layout changed since the last frame, or Kyro is working
// and the last one is repaintEvery old.
func (m *model) paintDue() bool {
	p := &m.paint
	now, layout := p.time(), m.layout()
	due := p.now || p.layout != "" && layout != p.layout || m.busy() && now.Sub(p.at) >= repaintEvery
	if due || p.at.IsZero() {
		p.now, p.at = false, now
	}
	p.layout = layout
	return due
}

// layout is what the frame's rows depend on that changes as a whole: the
// rows the bottom area takes and the box open in it, or the work view.
func (m *model) layout() string {
	box := ""
	switch {
	case m.workShown():
		return "work"
	case m.perm != nil:
		box = "permission"
	case m.ask != nil:
		box = "question"
	case m.input != nil:
		box = "input"
	case m.pick != nil:
		box = "picker"
	}
	return fmt.Sprintf("%d %s", m.fv.footRows, box)
}

// busy reports whether Kyro is working: a turn or an agent is running, and
// no permission box or question waits for the user's answer. A workflow is
// work only while one of them runs: it keeps its step when a turn is
// stopped or ends on an error and when a session is opened again, with
// nothing running, and a screen drawn in full every ten seconds then would
// only flicker and lose what the user selected. It would do the same while
// a box waits for the answer, where the user may select the command to copy
// it before allowing it, whatever runs beside it: the status bar says Kyro
// is waiting for the answer then, and the screen is drawn in full as the
// box closes.
func (m *model) busy() bool {
	return m.perm == nil && m.ask == nil && (m.running || m.agentsStillWorking())
}

// repaintNow draws the whole screen again at the next frame, every part of
// it worked out afresh (ctrl+l).
func (m *model) repaintNow() {
	m.paint.now = true
	m.fullRedraw()
	m.dirty()
	m.sideAt, m.fv.headAt = time.Time{}, time.Time{}
}
