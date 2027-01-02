package tools

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"time"
)

// rawFeed passes a command's whole output on while it runs (Env.Output),
// for a program that shows all of it, where lineFeed samples a line for a
// screen: every finished line as a terminal would leave it, blank ones
// too, with kept passwords hidden, gathered for at most a tenth of a
// second or 16 KiB before it is passed on. A line is kept to its first
// 16 KiB. At most rawMax bytes go in all; what comes after is left out,
// and the last piece says so (the result has the output's end). A nil feed
// does nothing.
type rawFeed struct {
	mu      sync.Mutex
	out     func(string)
	scrub   func(string) string
	every   time.Duration
	buf     strings.Builder // finished lines not passed on yet
	sent    int             // bytes passed on so far
	cut     bool            // rawMax was reached: nothing more goes
	timer   *time.Timer     // set to pass buf on; nil when none is
	done    bool
	streams []*rawStream
}

// rawMax is the most a command's output passes on whole; rawBatch is how
// much waits at most before it is passed on.
const (
	rawMax   = 1 << 20
	rawBatch = 16 << 10
)

// rawCutLine ends what passed on of an output too long to pass on whole.
const rawCutLine = "[more output: the rest is left out here; the command's result has its end]\n"

func newRawFeed(out func(string), scrub func(string) string) *rawFeed {
	return &rawFeed{out: out, scrub: scrub, every: feedEvery}
}

// stream is a writer for one of the command's outputs: stdout and stderr
// each keep their own unfinished line.
func (f *rawFeed) stream() io.Writer {
	s := &rawStream{f: f}
	f.mu.Lock()
	f.streams = append(f.streams, s)
	f.mu.Unlock()
	return s
}

type rawStream struct {
	f    *rawFeed
	line []byte
}

func (s *rawStream) Write(p []byte) (int, error) {
	n := len(p)
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		part := p
		if i >= 0 {
			part = p[:i]
		}
		if room := feedLineMax - len(s.line); room > 0 {
			s.line = append(s.line, part[:min(len(part), room)]...)
		}
		if i < 0 {
			break
		}
		s.f.lineLocked(string(s.line))
		s.line = s.line[:0]
		p = p[i+1:]
	}
	return n, nil
}

// lineLocked takes one finished line; the caller holds f.mu.
func (f *rawFeed) lineLocked(raw string) {
	if f.done || f.cut {
		return
	}
	l := strings.TrimRight(TerminalText(raw), "\r")
	if f.scrub != nil {
		l = f.scrub(l)
	}
	if f.sent+f.buf.Len()+len(l)+1 > rawMax {
		f.cut = true
		f.buf.WriteString(rawCutLine)
		f.passLocked()
		return
	}
	f.buf.WriteString(l)
	f.buf.WriteByte('\n')
	if f.buf.Len() >= rawBatch {
		f.passLocked()
		return
	}
	if f.timer == nil {
		f.timer = time.AfterFunc(f.every, f.due)
	}
}

// passLocked passes on what waits; the caller holds f.mu.
func (f *rawFeed) passLocked() {
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	if f.buf.Len() == 0 {
		return
	}
	text := f.buf.String()
	f.buf.Reset()
	f.sent += len(text)
	f.out(text)
}

// due passes on what waited its tenth of a second.
func (f *rawFeed) due() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.timer = nil
	if !f.done {
		f.passLocked()
	}
}

// flush takes the lines left unfinished when the command ended and passes
// on all that waits. Nothing is passed on after it.
func (f *rawFeed) flush() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.done {
		return
	}
	for _, s := range f.streams {
		if len(s.line) > 0 {
			f.lineLocked(string(s.line))
			s.line = nil
		}
	}
	f.passLocked()
	f.done = true
}
