package tea

import "io"

// PaintAll, anywhere in a view, has the renderer draw that frame in full:
// every line written again from the top left, with the terminal's colours,
// character set, scrolling region and origin set back first, whatever it
// believes is on the screen already. Whatever left the screen out of step
// with the frames (a line the terminal drew wider than it was measured,
// output from elsewhere), the frame puts it right. The renderer never
// draws the mark itself. A view drawn between two frames keeps the mark for
// the next one.
const PaintAll = "\x1b]8888;paint-all\x07"

// paintReset is what a frame drawn in full starts with: colours off, the
// ASCII character set, no scrolling region and no origin mode, each of
// which something written past the renderer may have left on.
const paintReset = "\x1b[0m\x1b(B\x1b[r\x1b[?6l"

// Synchronized Output (mode 2026): a terminal that has it shows a frame
// only once the whole of it has come, so a frame drawn in full never
// flickers.
const (
	syncBegin = "\x1b[?2026h"
	syncEnd   = "\x1b[?2026l"
)

// WithSyncOutput has every frame drawn in synchronised output. Only for a
// terminal that has it; the program cannot tell.
func WithSyncOutput() ProgramOption {
	return func(p *Program) {
		p.syncOutput = true
	}
}

// rawMsg is a sequence for the terminal itself, written between frames.
type rawMsg string

// Raw writes seq to the terminal between two frames, never inside one: a
// sequence that draws nothing, such as the bell, a notification, the
// clipboard or the window's progress. The program's Raw does the same from
// any goroutine.
func Raw(seq string) Cmd {
	return func() Msg { return rawMsg(seq) }
}

// Raw writes seq to the terminal between two frames, from any goroutine,
// the program's own included; before the program runs, at once.
func (p *Program) Raw(seq string) {
	if r, ok := p.renderer.(*standardRenderer); ok && r != nil {
		r.raw(seq)
		return
	}
	if p.output != nil {
		_, _ = io.WriteString(p.output, seq)
	}
}

// raw writes seq while no frame is being written.
func (r *standardRenderer) raw(seq string) {
	r.mtx.Lock()
	defer r.mtx.Unlock()
	r.execute(seq)
}
