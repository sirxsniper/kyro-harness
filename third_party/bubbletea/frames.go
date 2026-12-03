package tea

import "io"

// Frames is the renderer without a program around it: each Draw writes one
// frame to the output at once, as the running program's ticker does, and Do
// carries out the messages the program hands the renderer. Kyro's tests
// replay a session through it into a model of a terminal.
type Frames struct{ r *standardRenderer }

// NewFrames is a renderer for a window width by height, on the alternate
// screen, as the full window draws.
func NewFrames(out io.Writer, width, height int) *Frames {
	f := &Frames{r: newRenderer(out, false, defaultFPS).(*standardRenderer)}
	f.Do(WindowSizeMsg{Width: width, Height: height})
	f.Do(EnterAltScreen())
	return f
}

// Do carries out msg as the program does for the renderer: a window size,
// the alternate screen, clearing, the window title, a repaint.
func (f *Frames) Do(msg Msg) {
	switch msg := msg.(type) {
	case clearScreenMsg:
		f.r.clearScreen()
	case enterAltScreenMsg:
		f.r.enterAltScreen()
	case exitAltScreenMsg:
		f.r.exitAltScreen()
	case setWindowTitleMsg:
		f.r.setWindowTitle(string(msg))
	}
	f.r.handleMessages(msg)
}

// SyncOutput has the frames drawn in synchronised output, as
// WithSyncOutput does.
func (f *Frames) SyncOutput() { f.r.syncOutput = true }

// Draw writes view as the next frame.
func (f *Frames) Draw(view string) {
	f.r.write(view)
	f.r.flush()
}
